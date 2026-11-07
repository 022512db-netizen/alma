//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const cvDbgReply = "Sure. Here is a short answer that streams in a few words at a time, so the debug panel has something to watch."

// cvDbgFakeLLM streams cvDbgReply a word per 15 ms, as cvdbg/ref.mjs's.
func cvDbgFakeLLM(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[{"id":"fake-1","object":"model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Title"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		chunk := func(delta, finish string) {
			d, _ := json.Marshal(delta)
			fin := "null"
			if finish != "" {
				fin = `"` + finish + `"`
			}
			fmt.Fprintf(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":%s}]}\n\n", d, fin)
			fl.Flush()
		}
		for _, wd := range strings.SplitAfter(cvDbgReply, " ") {
			chunk(wd, "")
			time.Sleep(15 * time.Millisecond)
		}
		chunk("", "stop")
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String() + "/v1"
}

// TestE2EChatviewDebug shoots the debug panel as cvdbg/ref.mjs shoots
// Electron: the toggle and its tooltips, each tab before and after a
// streamed reply, an expanded SSE row, Clear, a drag and both resizes,
// light and dark.
func TestE2EChatviewDebug(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	cvDebugEnabled = func() bool { return true }
	llm := cvDbgFakeLLM(t)
	req := func(method, path string, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		r, err := http.NewRequest(method, base+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"toolModel":  map[string]any{"model": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	at := func(sec int) string {
		return time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC).Add(time.Duration(sec) * time.Second).Format("2006-01-02T15:04:05.000Z")
	}
	msgs := []any{
		map[string]any{"id": "cv-dbg-1", "role": "user", "parts": []any{map[string]any{"type": "text", "text": "Hello there"}},
			"_parentId": nil, "_depth": 0, "_metadata": map[string]any{}, "_createdAt": at(10)},
		map[string]any{"id": "cv-dbg-2", "role": "assistant", "parts": []any{map[string]any{"type": "step-start"},
			map[string]any{"type": "text", "text": "Hi! How can I help?", "state": "done"}},
			"_parentId": "cv-dbg-1", "_depth": 1, "_metadata": map[string]any{"model": "fake:fake-1"}, "_createdAt": at(20)},
	}
	req("POST", "/api/data/import", map[string]any{"data": map[string]any{"threads": []any{map[string]any{
		"id": "cv-dbg", "title": "Debug thread", "model": "fake:fake-1",
		"metadata":  map[string]any{"activePath": []any{"cv-dbg-1", "cv-dbg-2"}},
		"createdAt": at(0), "updatedAt": at(20), "messages": msgs}}}})

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	find := func(s string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q on screen", s)
		}
		return r
	}
	clickText := func(s string) {
		r := find(s)
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	}
	drag := func(x0, y0, x1, y1 float32) {
		tt.Move(x0, y0)
		tt.Press(x0, y0)
		settle(16 * time.Millisecond)
		for i := 1; i <= 8; i++ {
			f := float32(i) / 8
			tt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
			settle(16 * time.Millisecond)
		}
		tt.Release(x1, y1)
		settle(16 * time.Millisecond)
	}
	away := func(d time.Duration) {
		tt.Move(10, 400)
		settle(d)
	}

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		name := func(s string) string { return scheme + "-" + s }
		// A fresh panel, as ref.mjs clears localStorage per context.
		cvDbg = cvDebug{}
		_ = os.Remove(cvDbgGeoPath())
		a.sidebarShown = true
		a.navigate("cv-dbg")
		p.until(t, "thread", 10*time.Second, tt, func() bool {
			ts := a.states["cv-dbg"]
			return a.current == "cv-dbg" && ts != nil && ts.data != nil
		})
		settle(2500 * time.Millisecond)
		away(400 * time.Millisecond)
		shot(t, tt, name("dbg-1-rest"))

		tb := cvDbg.toggleR
		t.Logf("toggle %+v (Electron x 1174 y 776.75 29.25²)", tb)
		tx, ty := tb.X+tb.W/2, tb.Y+tb.H/2
		// The tooltip's animate-in, frame by frame on the Tester clock:
		// the 300 ms delay, then fade + zoom-95 + slide over 150 ms.
		tt.Move(tx, ty)
		tt.Frame()
		tt.Advance(cvTipDelay)
		tt.Frame()
		for i := 0; i < 5; i++ {
			shot(t, tt, name(fmt.Sprintf("dbg-1a-tip-f%d", i)))
			tt.Advance(40 * time.Millisecond)
			tt.Frame()
		}
		settle(1200 * time.Millisecond)
		if r, ok := tt.Find("Show debug panel"); ok {
			t.Logf("tip text %+v (Electron box 1134.5,746 108.4x24.8)", r)
		}
		shot(t, tt, name("dbg-1b-toggle-tip"))
		tt.ClickAt(tx, ty)
		away(600 * time.Millisecond)
		if !cvDbg.visible {
			t.Fatal("the toggle did not open the panel")
		}
		shot(t, tt, name("dbg-2-stream"))

		clickText("Scroll")
		away(400 * time.Millisecond)
		shot(t, tt, name("dbg-3-scroll"))

		clickText("SSE")
		away(800 * time.Millisecond)
		p.until(t, "sse connected", 5*time.Second, tt, func() bool { return cvDbg.sse.connected })
		settle(100 * time.Millisecond)
		shot(t, tt, name("dbg-4-sse"))

		a.send("Stream something")
		// Wait on the frames themselves, not a fixed 5s: on a loaded mac1
		// the turn's first SSE lines sometimes landed after the window.
		deadline := time.Now().Add(20 * time.Second)
		for len(cvDbg.sse.entries) == 0 && time.Now().Before(deadline) {
			settle(100 * time.Millisecond)
		}
		settle(3000 * time.Millisecond)
		away(400 * time.Millisecond)
		if len(cvDbg.sse.entries) == 0 {
			t.Errorf("no SSE events arrived (connected=%v)", cvDbg.sse.connected)
		}
		shot(t, tt, name("dbg-5-sse-events"))
		// The last row (the list follows the end), as ref.mjs clicks.
		if n := len(cvDbg.sse.entries); n > 0 {
			clickText(cvDbg.sse.entries[n-1].elapsed)
		}
		away(400 * time.Millisecond)
		shot(t, tt, name("dbg-5b-sse-expanded"))

		clickText("Stream")
		away(400 * time.Millisecond)
		if cvDbg.stream.total == 0 {
			t.Error("the stream tab saw no text")
		}
		shot(t, tt, name("dbg-6-stream-after"))

		clickText("Scroll")
		away(400 * time.Millisecond)
		shot(t, tt, name("dbg-7-scroll-after"))
		clickText("Clear")
		away(300 * time.Millisecond)
		if len(cvDbg.scroll.log) != 0 {
			t.Error("Clear left the scroll log")
		}
		shot(t, tt, name("dbg-7b-scroll-cleared"))
		clickText("Stream")
		settle(100 * time.Millisecond)

		h := find("⠿ Debug")
		g0 := cvDbg.geo
		drag(h.X+10, h.Y+5, h.X+10-200, h.Y+5-120)
		away(300 * time.Millisecond)
		if g := cvDbg.geo; g.X != g0.X-200 || g.Y != g0.Y-120 {
			t.Errorf("drag: geo %+v from %+v", g, g0)
		}
		shot(t, tt, name("dbg-8-dragged"))
		g := cvDbg.geo
		drag(g.X+g.Width-1, g.Y+40, g.X+g.Width-101, g.Y+40)
		drag(g.X+1, g.Y+40, g.X-59, g.Y+40)
		away(300 * time.Millisecond)
		if b, err := os.ReadFile(cvDbgGeoPath()); err == nil {
			t.Logf("geo %s", b)
		}
		if w := cvDbg.geo.Width; w != g.Width-100+60 {
			t.Errorf("resize: width %v from %v", w, g.Width)
		}
		shot(t, tt, name("dbg-9-resized"))

		tt.Move(tx, ty)
		settle(1200 * time.Millisecond)
		shot(t, tt, name("dbg-10-toggle-on-tip"))
		tt.ClickAt(tx, ty)
		away(600 * time.Millisecond)
		shot(t, tt, name("dbg-11-closed"))
	}
}
