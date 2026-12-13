//go:build e2e

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

const (
	imgReplyThink  = "用户发来一张图片，问颜色。我看到这是一张纯红色的方块图。应当简短回答。"
	imgReplyAnswer = "这张图片是红色的。"
)

// imgReplyLLM streams reasoning_content, then the answer, as DeepSeek-style
// OpenAI-compatible endpoints do.
func imgReplyLLM(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[{"id":"think-1","object":"model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"think-1","choices":[{"index":0,"message":{"role":"assistant","content":"红色"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		send := func(delta map[string]any, fin any) {
			b, _ := json.Marshal(map[string]any{"id": "x", "object": "chat.completion.chunk", "created": 1, "model": "think-1",
				"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": fin}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
		send(map[string]any{"role": "assistant"}, nil)
		for _, r := range []rune(imgReplyThink) {
			send(map[string]any{"reasoning_content": string(r)}, nil)
			time.Sleep(10 * time.Millisecond)
		}
		for _, r := range []rune(imgReplyAnswer) {
			send(map[string]any{"content": string(r)}, nil)
			time.Sleep(20 * time.Millisecond)
		}
		send(map[string]any{}, "stop")
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String() + "/v1"
}

// TestE2EImageReplyStays: a message with an image, answered by a model that
// thinks first, keeps its answer on screen after the turn ends (email
// feedback 2026-12-12: the answer vanished within a second and the thinking
// showed in its place).
func TestE2EImageReplyStays(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := os.Getenv("IMGREPLY_LLM") // a model the server can reach, when it runs elsewhere
	if llm == "" {
		llm = imgReplyLLM(t)
	}
	// IMGREPLY_MODEL names a vision model (gpt-4o), for a server whose
	// model opens the attached image with Read before it answers.
	model := os.Getenv("IMGREPLY_MODEL")
	if model == "" {
		model = "think-1"
	}
	ctx := context.Background()
	c := api.NewClient(base)
	body := map[string]any{"id": "thinkfake", "name": "ThinkFake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{model}, "apiFormat": "openai-chat"}
	b, _ := json.Marshal(body)
	resp, err := http.Post(base+"/api/providers", "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		req, _ := http.NewRequest(http.MethodPut, base+"/api/providers/thinkfake", strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		if resp, err = http.DefaultClient.Do(req); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if err := c.UpdateSettings(ctx, map[string]any{
		"chat":       map[string]any{"defaultModel": "thinkfake:" + model},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	th, err := c.CreateThread(ctx, map[string]any{"title": "Image reply", "model": "thinkfake:" + model})
	if err != nil {
		t.Fatal(err)
	}

	imgPath := filepath.Join(t.TempDir(), "red.png")
	im := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			im.Set(x, y, color.RGBA{220, 30, 30, 255})
		}
	}
	f, _ := os.Create(imgPath)
	_ = png.Encode(f, im)
	f.Close()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	var evLog []string
	var evMu sync.Mutex
	rec := &api.Socket{URL: c.WSURL("/ws/threads"), OnEvent: func(ev api.Event) {
		if ev.ThreadID() != th.ID && !strings.Contains(string(ev.Data), th.ID) {
			return
		}
		evMu.Lock()
		evLog = append(evLog, time.Now().Format("15:04:05.000")+" "+ev.Type+" "+imgTrunc(string(ev.Data), 1500))
		evMu.Unlock()
	}}
	rctx, rcancel := context.WithCancel(ctx)
	go rec.Run(rctx)
	defer rcancel()
	dumpState := func(tag string) {
		ts := a.states[th.ID]
		var b strings.Builder
		for i := range ts.data.Messages {
			m := &ts.data.Messages[i]
			fmt.Fprintf(&b, "%s %s", m.ID, m.Role())
			for _, pt := range m.Message.Parts {
				fmt.Fprintf(&b, " | %s:%s:%q", pt.Type, pt.State, imgTrunc(pt.Text, 40))
			}
			if acc := ts.accs[m.ID]; acc != nil {
				fmt.Fprintf(&b, "  [acc epoch=%q last=%d pending=%d stale=%d parts=%d]", acc.Epoch, acc.LastSeq, acc.PendingCount(), acc.StaleSnapshots, len(acc.Msg.Message.Parts))
				for _, pt := range acc.Msg.Message.Parts {
					fmt.Fprintf(&b, " <%s:%q>", pt.Type, imgTrunc(pt.Text, 40))
				}
			}
			b.WriteString("\n")
		}
		evMu.Lock()
		ev := strings.Join(evLog, "\n")
		evMu.Unlock()
		t.Logf("%s state:\n%s\nevents:\n%s", tag, b.String(), ev)
		if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, tag+"-events.log"), []byte(b.String()+"\n----\n"+ev), 0o644)
		}
	}

	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0
	})
	a.openThread(th.ID)
	p.until(t, "thread", 10*time.Second, tt, func() bool {
		ts := a.states[th.ID]
		return ts != nil && ts.data != nil
	})
	a.cmpAddPath(th.ID, imgPath)
	p.until(t, "upload", 10*time.Second, tt, func() bool {
		for _, at := range a.cmp.atts[th.ID] {
			if at.dataURL != "" && !at.uploading {
				return true
			}
		}
		return false
	})
	if !a.cmpSubmit(th.ID, "这张图片是什么颜色？") {
		t.Fatal("submit refused")
	}
	answerShown := false
	frame := 0
	deadline := time.Now().Add(30 * time.Second)
	p.until(t, "answer streamed", 40*time.Second, tt, func() bool {
		if time.Now().After(deadline) {
			dumpState("timeout")
			t.Fatal("answer never shown in full")
		}
		tt.Advance(16 * time.Millisecond)
		frame++
		if frame%20 == 0 {
			shot(t, tt, fmt.Sprintf("imgreply-%03d", frame/20))
		}
		answerShown = answerShown || tt.HasText(imgReplyAnswer)
		return answerShown && !a.generating[th.ID]
	})
	end := time.Now().Add(4 * time.Second)
	lost := ""
	p.until(t, "settle", 10*time.Second, tt, func() bool {
		tt.Advance(50 * time.Millisecond)
		if !tt.HasText(imgReplyAnswer) && lost == "" {
			ts := a.states[th.ID]
			var dump []string
			for i := range ts.data.Messages {
				m := &ts.data.Messages[i]
				var ps []string
				for _, pt := range m.Message.Parts {
					ps = append(ps, pt.Type+":"+pt.State+":"+imgTrunc(pt.Text, 20))
				}
				dump = append(dump, m.ID+" "+m.Role()+" "+strings.Join(ps, " | "))
			}
			lost = strings.Join(dump, "\n")
			shot(t, tt, "imgreply-lost")
		}
		return time.Now().After(end)
	})
	shot(t, tt, "imgreply-final")
	dumpState("final")
	if lost != "" {
		t.Errorf("the answer left the screen after the turn ended; messages:\n%s\ntexts: %q", lost, tt.Texts())
	}
	if !tt.HasText(imgReplyAnswer) {
		t.Errorf("answer not on screen at the end: %q", tt.Texts())
	}
}

func imgTrunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
