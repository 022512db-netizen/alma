//go:build e2e

// End-to-end: the native App against a real alma-server (ALMA_E2E_URL),
// with a fake OpenAI-compatible model that streams. Run by scripts/e2e.sh.
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/ledger"
)

const fakeReply = "Hello from **native** Alma. Here is a list:\n\n1. one\n2. two\n\n```go\nfmt.Println(\"hi\")\n```\n\n- alpha\n- beta\n"

// fakeLLM serves /v1/chat/completions (streaming and not) and /v1/models.
func fakeLLM(t *testing.T) string {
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
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Say hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		chunk := func(delta string, finish string) {
			d, _ := json.Marshal(delta)
			fin := "null"
			if finish != "" {
				fin = `"` + finish + `"`
			}
			fmt.Fprintf(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":%s}]}\n\n", d, fin)
			fl.Flush()
		}
		words := strings.SplitAfter(fakeReply, " ")
		for _, wd := range words {
			chunk(wd, "")
			time.Sleep(15 * time.Millisecond)
		}
		chunk("", "stop")
		// No usage chunk, as in scripts/reference.mjs: the server then
		// estimates the context (system prompt, tools), as the gauge shows.
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String() + "/v1"
}

type pump struct {
	ch chan func()
}

func (p *pump) post(fn func()) { p.ch <- fn }

// until runs posted UI work (and frames) until cond holds.
func (p *pump) until(t *testing.T, what string, d time.Duration, tt *ui.Tester, cond func() bool) {
	t.Helper()
	deadline := time.After(d)
	tick := time.NewTicker(8 * time.Millisecond)
	defer tick.Stop()
	for !cond() {
		select {
		case fn := <-p.ch:
			fn()
		case <-tick.C:
			if tt != nil {
				tt.Frame()
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("ALMA_E2E_SHOTS")
	if dir == "" {
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tt.Image()); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(dir+"/"+name+".png", buf.Bytes(), 0o644)
	// Text boxes (DIPs) for the pixel-parity check against the Electron
	// DOM dump (scripts/reference.mjs).
	type box struct {
		Text       string
		X, Y, W, H float32
	}
	var boxes []box
	for _, s := range tt.Texts() {
		if r, ok := tt.Find(s); ok {
			boxes = append(boxes, box{s, r.X, r.Y, r.W, r.H})
		}
	}
	if b, err := json.Marshal(boxes); err == nil {
		_ = os.WriteFile(dir+"/"+name+".json", b, 0o644)
	}
}

func TestE2E(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	ctx := context.Background()

	// Provider "fake" with model fake-1 as the default.
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		// Another e2e test of this run made it, with its own fake LLM:
		// point it at this one.
		req, _ := http.NewRequest(http.MethodPut, base+"/api/providers/fake", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("create provider: %d", resp.StatusCode)
		}
	}
	c := api.NewClient(base)
	if err := c.UpdateSettings(ctx, map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}}); err != nil {
		t.Fatal(err)
	}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2) // the Electron references are @2x
	a.Connect(base)
	defer a.Close()

	p.until(t, "connect + thread list + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	tt.Frame()
	shot(t, tt, "1-home")

	// Send from home: creates the thread, optimistic row, streamed reply.
	a.send("Say hi")
	p.until(t, "thread created", 10*time.Second, tt, func() bool { return a.current != "" })
	id := a.current
	// The sent bubble's identity (postmortem/364): its list row and entry
	// motion are keyed by its send, which the server's row must carry.
	var sendKey any
	var sentEntry *mpEntry
	p.until(t, "sent bubble", 10*time.Second, tt, func() bool {
		ts := a.states[id]
		if ts == nil || ts.data == nil || len(ts.data.Messages) == 0 || ts.data.Messages[0].Role() != "user" {
			return false
		}
		sendKey, sentEntry = ts.rowKey(0), a.mpS().entry[ledger.SendKey(&ts.data.Messages[0])]
		return true
	})
	sawStreaming := false
	p.until(t, "assistant reply", 30*time.Second, tt, func() bool {
		ts := a.states[id]
		if ts == nil || ts.data == nil {
			return false
		}
		for _, m := range ts.data.Messages {
			if m.Role() == "assistant" && strings.Contains(messageText(&m), "native") && a.generating[id] {
				if !sawStreaming {
					shot(t, tt, "2-streaming")
				}
				sawStreaming = true
			}
		}
		if a.generating[id] {
			return false
		}
		for _, m := range ts.data.Messages {
			if m.Role() == "assistant" && strings.Contains(messageText(&m), "fmt.Println") {
				return true
			}
		}
		return false
	})
	ts := a.states[id]
	var roles []string
	for _, m := range ts.data.Messages {
		roles = append(roles, m.Role())
		if strings.HasPrefix(m.ID, "optimistic-") {
			t.Fatalf("optimistic row never reconciled: %s", m.ID)
		}
	}
	if strings.Join(roles, ",") != "user,assistant" {
		t.Fatalf("roles %v", roles)
	}
	if k := ts.rowKey(0); k != sendKey {
		t.Errorf("the sent row's list key changed when the server's row came: %v → %v", sendKey, k)
	}
	if e := a.mpS().entry[ledger.SendKey(&ts.data.Messages[0])]; sentEntry == nil || e != sentEntry {
		t.Errorf("the server's row has an entry motion of its own (%p, sent %p): the bubble floats in again", e, sentEntry)
	}
	t.Logf("streamed live: %v", sawStreaming)

	// A fresh fetch agrees with the live state (the ledger kept nothing extra).
	snap, err := c.Thread(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Messages) != len(ts.data.Messages) {
		t.Fatalf("live %d vs server %d messages", len(ts.data.Messages), len(snap.Messages))
	}
	if k := ledger.SendKey(&snap.Messages[0]); k != sendKey {
		t.Errorf("the server's row does not keep the send's optimisticId: key %v, sent %v", k, sendKey)
	}
	if messageText(&snap.Messages[1]) != messageText(&ts.data.Messages[1]) {
		t.Fatalf("live text differs from server:\nlive=%q\nsrv=%q", messageText(&ts.data.Messages[1]), messageText(&snap.Messages[1]))
	}
	// The server titles the thread from the fake model, as in the reference.
	p.until(t, "generated title", 15*time.Second, tt, func() bool {
		th := a.threadByID(id)
		return th != nil && th.Title != "" && th.Title != api.NewThreadTitle
	})
	tt.Advance(3 * time.Second) // let the word reveal finish
	if !tt.HasText("Say hi") {
		t.Fatalf("user message not on screen: %v", tt.Texts())
	}
	// The turn-end context_usage_update follows thread_generating:false.
	p.until(t, "context usage broadcast", 10*time.Second, tt, func() bool {
		u := a.ctxUsage[id]
		return u != nil && u.TotalTokens > 1000
	})
	tt.Frame()
	shot(t, tt, "3-done")

	// The interactive states, driven through real input.
	if r, ok := findContaining(tt, "Hello from"); ok {
		tt.Move(r.X+10, r.Y+r.H/2)
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, "3b-hover")
	} else {
		t.Logf("no assistant text on screen: %v", tt.Texts())
	}
	rowTitle := api.NewThreadTitle
	if th := a.threadByID(id); th != nil && th.Title != "" {
		rowTitle = th.Title
	}
	if r, ok := sidebarRow(tt, rowTitle); ok {
		// reference.mjs right-clicks the centre of the title text
		// (Playwright's getByText box), which lands at (43.85, 68.6) in
		// the 1:1 reference; click the same point so the menus line up.
		// With the Alma/Herdr switch shown (herdr-capable servers) the row
		// sits lower; aim at the found title's centre instead.
		rcx, rcy := float32(43.85), float32(68.6)
		if r.Y > 70 {
			rcx, rcy = r.X+min(r.W, 27.7)/2, r.Y+r.H/2
		}
		tt.RightClickAt(rcx, rcy)
		tt.Advance(200 * time.Millisecond)
		if a.menu == nil && a.sb.menu == nil { // sidebar_menu.go owns the row menu
			t.Error("right click opened no thread menu")
		}
		shot(t, tt, "5-thread-menu")
		tt.Key(0, ui.KeyEscape)
		a.menu = nil
		tt.Advance(300 * time.Millisecond)
		// The frames reference.mjs pauses the animations at.
		tt.RightClickAt(rcx, rcy)
		tt.Advance(50 * time.Millisecond)
		shot(t, tt, "5a-menu-in-50")
		tt.Advance(50 * time.Millisecond)
		shot(t, tt, "5a-menu-in-100")
		tt.Advance(500 * time.Millisecond)
		tt.Key(0, ui.KeyEscape)
		tt.Advance(50 * time.Millisecond)
		shot(t, tt, "5b-menu-out-50")
		tt.Advance(50 * time.Millisecond)
		shot(t, tt, "5b-menu-out-100")
		tt.Advance(500 * time.Millisecond)
		tt.RightClickAt(rcx, rcy)
		tt.Advance(400 * time.Millisecond)
		// The menu's Copy, not a message's: the one by the pointer.
		for _, r := range tt.FindAll("Copy") {
			if r.X >= rcx-20 && r.X <= rcx+240 && r.Y >= rcy-20 && r.Y <= rcy+120 {
				tt.Move(r.X+r.W/2, r.Y+r.H/2) // the submenu opens on hover
				tt.Advance(100 * time.Millisecond)
				tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
				break
			}
		}
		for i := 0; i < 10; i++ {
			tt.Advance(50 * time.Millisecond)
		}
		if err := tt.Click("Thread ID"); err != nil {
			t.Errorf("copy thread id: %v", err)
		}
		tt.Advance(100 * time.Millisecond)
		shot(t, tt, "5c-toast-in-100")
		tt.Advance(100 * time.Millisecond)
		shot(t, tt, "5c-toast-in-200")
		tt.Advance(5600 * time.Millisecond)
		if len(a.toasts) != 0 {
			t.Errorf("toast still up after its lifetime: %d", len(a.toasts))
		}
	}
	if err := tt.Click("fake-1"); err == nil {
		tt.Advance(200 * time.Millisecond)
		shot(t, tt, "6-model-menu")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	} else {
		t.Logf("model chip: %v", err)
	}
	// The command palette (Cmd+F): its 200ms entrance, at rest, a query
	// past the 300ms debounce, and the keyboard selection.
	tt.Move(700, 60)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Advance(50 * time.Millisecond)
	if !a.pal.open {
		t.Error("Cmd+F opened no palette")
	}
	shot(t, tt, "7a-search-in-50")
	// The sixth 60Hz tick lands a rounding error past 100ms.
	tt.Advance(51 * time.Millisecond)
	shot(t, tt, "7a-search-in-100")
	tt.Advance(1100 * time.Millisecond)
	shot(t, tt, "7-search")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(300 * time.Millisecond)
	if a.pal.open {
		t.Error("Escape left the palette open")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Advance(400 * time.Millisecond)
	tt.Type("Say")
	tt.Advance(400 * time.Millisecond)
	p.until(t, "palette thread search", 10*time.Second, tt, func() bool { return !a.pal.searching && len(a.pal.results) > 0 })
	tt.Advance(800 * time.Millisecond)
	shot(t, tt, "7b-search-query")
	if len(a.pal.results) == 0 {
		t.Error("the palette found no thread for \"Say\"")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(300 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Advance(400 * time.Millisecond)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Advance(800 * time.Millisecond)
	shot(t, tt, "7c-search-arrow")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(300 * time.Millisecond)
	if err := tt.Click("More"); err == nil {
		tt.Advance(200 * time.Millisecond)
		shot(t, tt, "8-more-menu")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
	// The assistant message's "more" menu: hover the message, press the
	// button left of the time, and catch messageMenuReveal mid-way.
	if r, ok := findContaining(tt, "Hello from"); ok {
		tt.Move(r.X+10, r.Y+r.H/2)
		tt.Advance(300 * time.Millisecond)
		clock := regexp.MustCompile(`^\d\d:\d\d [AP]M$`)
		var tr ui.Rect
		// The assistant's time: the first clock below its text (user
		// rows carry a time too, in their own hover toolbar).
		for _, x := range tt.Texts() {
			if !clock.MatchString(x) {
				continue
			}
			for _, b := range tt.FindAll(x) {
				if b.Y > r.Y && (tr.W == 0 || b.Y < tr.Y) {
					tr = b
				}
			}
		}
		if tr.W == 0 {
			t.Errorf("no message time on screen: %v", tt.Texts())
		} else {
			bx, by := tr.X-3.25-iconBtn/2, tr.Y+tr.H/2
			tt.Move(bx, by)
			tt.Advance(300 * time.Millisecond)
			tt.ClickAt(bx, by)
			tt.Advance(100 * time.Millisecond)
			shot(t, tt, "9a-msg-menu-100")
			tt.Advance(100 * time.Millisecond)
			shot(t, tt, "9a-msg-menu-200")
			tt.Advance(500 * time.Millisecond)
			shot(t, tt, "9-message-menu")
			if a.msgMenu == "" {
				t.Error("the message menu did not open")
			}
			tt.ClickAt(700, 60)
			tt.Frame()
		}
	}
	tt.Move(10, 400)
	tt.Frame()

	// Regenerate → a second version; switch back to the first.
	asstID := ts.data.Messages[1].ID
	t.Cleanup(func() {
		if t.Failed() {
			ts := a.states[id]
			t.Logf("toasts=%d generating=%v", len(a.toasts), a.generating[id])
			if ts != nil && ts.data != nil {
				for _, m := range ts.data.Messages {
					d := func(p *int) int {
						if p == nil {
							return -1
						}
						return *p
					}
					t.Logf("msg %s %s vc=%d vi=%d text=%q", m.ID, m.Role(), d(m.Metadata.VersionCount), d(m.Metadata.VersionIndex), messageText(&m))
				}
				if snap, err := c.Thread(ctx, id); err == nil {
					for _, m := range snap.Messages {
						t.Logf("server %s %s", m.ID, m.Role())
					}
				}
			}
		}
	})
	a.regenerate(id, asstID)
	p.until(t, "regenerated version", 30*time.Second, tt, func() bool {
		ts := a.states[id]
		if a.generating[id] || ts == nil || ts.data == nil || len(ts.data.Messages) != 2 {
			return false
		}
		vc := ts.data.Messages[1].Metadata.VersionCount
		return vc != nil && *vc == 2
	})
	cur := ts.data.Messages[1]
	a.switchVersion(id, cur.ID, "prev")
	p.until(t, "switched version", 10*time.Second, tt, func() bool {
		ts := a.states[id]
		vi := ts.data.Messages[1].Metadata.VersionIndex
		return vi != nil && *vi == 0 && len(ts.data.Messages) == 2
	})
	tt.Frame()
	shot(t, tt, "4-versions")

	// Title, rename, delete.
	a.renameThread(id, "Native E2E chat")
	p.until(t, "rename echoed", 10*time.Second, tt, func() bool {
		th := a.threadByID(id)
		return th != nil && th.Title == "Native E2E chat"
	})
	a.deleteThread(id)
	p.until(t, "thread gone on server", 10*time.Second, tt, func() bool {
		_, err := c.Thread(ctx, id)
		e, ok := err.(*api.Error)
		return ok && e.Status == 404
	})
	if a.threadByID(id) != nil {
		t.Fatal("deleted thread still listed")
	}
}

// findContaining finds the first on-screen text containing s.
func findContaining(tt *ui.Tester, s string) (ui.Rect, bool) {
	for _, x := range tt.Texts() {
		if strings.Contains(x, s) {
			return tt.Find(x)
		}
	}
	return ui.Rect{}, false
}

// sidebarRow finds a sidebar thread row's title, below the title strip
// (the strip's New Chat button carries the same label).
func sidebarRow(tt *ui.Tester, title string) (ui.Rect, bool) {
	r, ok := tt.Find(title)
	if ok && r.Y > 50 && r.X < 270 {
		return r, true
	}
	// Rows start under the 46.5px strip inside the 8px-inset card.
	return ui.Rect{X: 30, Y: 8 + 46.5, W: 200, H: 29.3}, true
}
