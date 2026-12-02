//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EChatview shoots the chat view chrome as the scratchpad's
// cvref/ref.mjs shoots Electron: cv-1 long thread … cv-7 no-provider
// home, light and dark, plus the scroll button's and the gauge
// popover's motion frames.
func TestE2EChatview(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	req := func(method, path string, body any) map[string]any {
		t.Helper()
		var rd *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		} else {
			rd = bytes.NewReader(nil)
		}
		r, err := http.NewRequest(method, base+path, rd)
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
	provider := map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"}
	req("POST", "/api/providers", provider)
	req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})

	// Imported in the renderer's stored shape (ref.mjs seeds the same):
	// step-start + done text, model metadata, fixed ids and times.
	at := func(sec int) string {
		return time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC).Add(time.Duration(sec) * time.Second).Format("2006-01-02T15:04:05.000Z")
	}
	chain := func(tid string, texts []string) ([]any, []any) {
		var msgs, path []any
		for k, text := range texts {
			i := k + 1
			id := fmt.Sprintf("%s-%d", tid, i)
			var parent any
			if k > 0 {
				parent = fmt.Sprintf("%s-%d", tid, k)
			}
			m := map[string]any{"id": id, "role": "user", "parts": []any{map[string]any{"type": "text", "text": text}},
				"_parentId": parent, "_depth": k, "_metadata": map[string]any{}, "_createdAt": at(i * 10)}
			if k%2 == 1 {
				m["role"] = "assistant"
				m["parts"] = []any{map[string]any{"type": "step-start"}, map[string]any{"type": "text", "text": text, "state": "done"}}
				m["_metadata"] = map[string]any{"model": "fake:fake-1"}
			}
			msgs = append(msgs, m)
			path = append(path, id)
		}
		return msgs, path
	}
	thread := func(id, title string, texts []string) map[string]any {
		msgs, path := chain(id, texts)
		return map[string]any{"id": id, "title": title, "model": "fake:fake-1", "metadata": map[string]any{"activePath": path},
			"createdAt": at(0), "updatedAt": at(len(msgs) * 10), "messages": msgs}
	}
	var lorem []string
	for i := 1; i <= 40; i++ {
		lorem = append(lorem, fmt.Sprintf("Message %d: the quick brown fox jumps over the lazy dog, and then keeps running across the field until the evening light fades.", i))
	}
	ws := req("POST", "/api/workspaces", map[string]any{"path": "/tmp", "name": "cvdemo"})
	metaT := thread("cv-meta", "Meta thread", []string{"Hello there", "Hi! How can I help?"})
	metaT["workspaceId"] = ws["id"]
	req("POST", "/api/data/import", map[string]any{"data": map[string]any{"threads": []any{thread("cv-long", "Long thread", lorem), metaT}}})
	long, meta := "cv-long", "cv-meta"
	req("PUT", "/api/threads/"+meta, map[string]any{"isIncognito": true})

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
	// step advances the clock by d without draining I/O, for motion frames.
	step := func(d time.Duration) {
		for ; d > 0; d -= 4 * time.Millisecond {
			tt.Advance(min(d, 4*time.Millisecond))
			tt.Frame()
		}
	}
	loaded := func(id string) {
		p.until(t, "thread "+id, 10*time.Second, tt, func() bool {
			ts := a.states[id]
			return a.current == id && ts != nil && ts.data != nil
		})
	}

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		name := func(s string) string { return scheme + "-" + s }
		a.sidebarShown = true
		a.navigate("")
		settle(800 * time.Millisecond)

		a.navigate(long)
		loaded(long)
		settle(1500 * time.Millisecond)
		// As ref.mjs: pin to the bottom before the at-rest shot.
		tt.Move(700, 300)
		for range 4 {
			tt.Scroll(700, 300, 0, 20000)
			settle(150 * time.Millisecond)
		}
		settle(800 * time.Millisecond)
		tt.Move(10, 400)
		settle(400 * time.Millisecond)
		shot(t, tt, name("cv-1-long"))

		tt.Move(700, 300)
		for range 6 {
			tt.Scroll(700, 300, 0, -300)
			settle(60 * time.Millisecond)
		}
		settle(800 * time.Millisecond)
		tt.Move(10, 400)
		settle(400 * time.Millisecond)
		shot(t, tt, name("cv-2-scrolled"))
		// The scroll button: circle 32.5 centered at (772.5, 683).
		tt.Move(772.5, 683)
		step(100 * time.Millisecond)
		shot(t, tt, name("cv-2b-btn-hover-100"))
		step(100 * time.Millisecond)
		shot(t, tt, name("cv-2b-btn-hover-200"))
		settle(500 * time.Millisecond)
		shot(t, tt, name("cv-2c-btn-hovered"))
		tt.ClickAt(772.5, 683)
		tt.Move(10, 400)
		settle(1500 * time.Millisecond)
		shot(t, tt, name("cv-2d-followed"))

		// The gauge trigger (Electron: 499.5, 782.8, 42.9 x 17.3).
		p.until(t, "context usage", 10*time.Second, tt, func() bool { return a.ctxUsage[long] != nil })
		settle(200 * time.Millisecond)
		tt.ClickAt(521, 791.4)
		step(50 * time.Millisecond)
		shot(t, tt, name("cv-5a-gauge-in-50"))
		step(50 * time.Millisecond)
		shot(t, tt, name("cv-5a-gauge-in-100"))
		settle(400 * time.Millisecond)
		shot(t, tt, name("cv-5-gauge"))
		tt.Key(0, ui.KeyEscape)
		a.cv.gaugeOpen = false
		settle(400 * time.Millisecond)

		a.navigate(meta)
		loaded(meta)
		settle(1500 * time.Millisecond)
		// settle runs on the wall clock: on a busy machine its 1.5s held
		// two frames, 16ms of the window's clock, and the meta row was
		// still dimmed on the old thread's count. Its swap and rise take
		// 70+160ms of the window's time.
		step(400 * time.Millisecond)
		tt.Move(10, 400)
		settle(400 * time.Millisecond)
		shot(t, tt, name("cv-3-meta"))
		// The meta row is level with the back button and the window's
		// buttons: its middle on theirs, not 6pt above in the 39pt strip.
		if r, ok := tt.Find("2 messages"); !ok {
			t.Error("no \"2 messages\" in the title strip")
		} else if mid := r.Y + r.H/2; mid < cvNavMid-1 || mid > cvNavMid+1 {
			t.Errorf("the meta row's middle is at y=%.1f, the back button's at %.1f", mid, cvNavMid)
		}

		// The back button (Electron: 269, 12.1, 22.75 square).
		tt.Move(280.4, 23.5)
		settle(1200 * time.Millisecond)
		shot(t, tt, name("cv-6-back-tip"))
		tt.Move(10, 400)
		settle(400 * time.Millisecond)

		a.sidebarShown = false
		step(100 * time.Millisecond)
		shot(t, tt, name("cv-4a-collapse-100"))
		settle(1200 * time.Millisecond)
		shot(t, tt, name("cv-4-collapsed"))
		// The reference reloads here, which shows the sidebar again.
		a.sidebarShown = true
		a.navigate("")
		settle(1500 * time.Millisecond)
		shot(t, tt, name("cv-4b-collapsed-home"))

		a.cvOpenDate("2026-10-30..2026-10-31~UTC")
		p.until(t, "date page", 10*time.Second, tt, func() bool { return !a.cv.date.loading && a.cv.date.valid })
		tt.Move(10, 400)
		settle(2500 * time.Millisecond)
		shot(t, tt, name("cv-8-date"))
		a.navigate("")
		settle(500 * time.Millisecond)

		req("DELETE", "/api/providers/fake", nil)
		a.loadModels(a.client)
		p.until(t, "providers gone", 10*time.Second, tt, func() bool { return a.cv.provNone })
		tt.Move(10, 400)
		settle(1500 * time.Millisecond)
		shot(t, tt, name("cv-7-noprov"))
		req("POST", "/api/providers", provider)
		req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}})
		a.loadModels(a.client)
		p.until(t, "providers back", 10*time.Second, tt, func() bool { return !a.cv.provNone && len(a.models) > 0 })
		settle(500 * time.Millisecond)
	}
}
