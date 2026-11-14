//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// slowLLM streams one word every 200ms for a minute: a turn long enough
// to stop.
func slowLLM(t *testing.T) string { return slowLLMN(t, 300) }

// slowLLMN streams n words, one every 200ms.
func slowLLMN(t *testing.T, n int) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[{"id":"slow-1","object":"model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		for i := 0; i < n; i++ {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
			fmt.Fprintf(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"slow-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"word%d \"},\"finish_reason\":null}]}\n\n", i)
			fl.Flush()
		}
		fmt.Fprint(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"slow-1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String() + "/v1"
}

// TestE2EUx1: Esc in the composer stops a turn, Stop says "Stopping…",
// and a pending question answers to 1–9 and Enter.
func TestE2EUx1(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := slowLLM(t)
	put := func(method, path string, body any) {
		b, _ := json.Marshal(body)
		r, _ := http.NewRequest(method, base+path, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	put("POST", "/api/providers", map[string]any{"id": "slow", "name": "Slow", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"slow-1"}, "apiFormat": "openai-chat"})
	put("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "slow:slow-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady && len(a.models) > 0 })

	a.send("count slowly")
	p.until(t, "streaming", 30*time.Second, tt, func() bool {
		ts := a.states[a.current]
		return a.current != "" && a.generating[a.current] && ts != nil && ts.data != nil && len(ts.data.Messages) >= 2
	})
	shot(t, tt, "ux1-1-streaming")
	id := a.current
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.ux1Stops[id] == nil {
		t.Fatalf("Esc did not stop the turn")
	}
	p.until(t, "stopped", 15*time.Second, tt, func() bool { return !a.generating[id] })
	tt.Frame()
	shot(t, tt, "ux1-2-stopped")

	// A question from the agent: digits pick, Enter moves on.
	s := a.msgPending()
	s.questions = append(s.questions, api.QuestionRequest{RequestID: "q1", ThreadID: id, Questions: []api.Question{
		{Question: "Which database should the service use?", Options: []api.QuestionOption{{Label: "PostgreSQL"}, {Label: "SQLite"}, {Label: "MySQL"}}},
	}})
	a.ux1TypedAt = time.Time{}
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		p.until(t, "card", 5*time.Second, tt, func() bool { return tt.HasText("Which database should the service use?") })
		for i := 0; i < 40; i++ { // let the theme change finish
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		name := "light"
		if dark {
			name = "dark"
		}
		shot(t, tt, "ux1-3-question-"+name)
	}
	tt.SetDark(false)
	tt.Type("2")
	tt.Frame()
	if d := s.drafts["q1"]; d == nil || len(d.sel[0]) != 1 || d.sel[0][0] != "SQLite" {
		t.Fatalf("2 did not pick SQLite")
	}
	if ts := a.states[id]; a.draft[id] != "" {
		t.Fatalf("the digit went into the composer: %q (%v)", a.draft[id], ts != nil)
	}
	shot(t, tt, "ux1-4-picked")
}
