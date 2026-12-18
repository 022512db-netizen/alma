//go:build e2e

package app

// Herdr chat message card alignment with Alma Chat (ux58_hdc_turn_footer.go,
// hdc_msgmenu.go):
//   - Assistant reply footer offers Reply, Copy, Read Aloud, Live Translate,
//     Retry (retries the turn's user message), and More menu (Copy as Markdown,
//     Copy as Plain Text, Reply, Read Aloud, Retry, Rewind to here, Create Branch).
//   - A turn is one message: its replies before tool calls have no action
//     bar of their own, the turn's one shows under its last reply.
//   - User bubbles offer Time, Reply, Copy, Retry, Edit, Rewind to here, and
//     More menu.

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const hdcCardAlignFixture = `{"page":{"start":0,"end":4,"items":[
{"id":"u1","kind":"user","text":"Check **the** reset handler.","time":"2026-11-02T09:00:00Z"},
{"id":"a1","kind":"assistant","text":"Checking the ` + "`reset`" + ` handler first.","time":"2026-11-02T09:00:05Z"},
{"id":"t1","kind":"tool","time":"2026-11-02T09:00:10Z","tool":{"id":"call1","name":"Read","summary":"Chat.tsx","done":true}},
{"id":"a2","kind":"assistant","text":"**Done!** Updated ` + "`isTurnTransition`" + ` in [Chat.tsx](https://example.com).","time":"2026-11-02T09:01:00Z"}
]},"queued":[],"settings":{"model":"claude-opus-5-5","effort":"medium","cwd":"/Users/me/alma","gitBranch":"main","contextTokens":12034},"home":"/Users/me"}`

func TestE2EHdcCardAlign(t *testing.T) {
	var mu sync.Mutex
	var rewinds []map[string]string
	var branches []map[string]string
	var prompts []string

	hdcE2EFixture = func(fx *hdcFixture) { fx.Chats["p2"] = json.RawMessage(hdcCardAlignFixture) }
	hdcE2EMux = func(mux *http.ServeMux) {
		mux.HandleFunc("/api/herdr/rewind", func(rw http.ResponseWriter, r *http.Request) {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			rewinds = append(rewinds, body)
			mu.Unlock()
			rw.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(rw).Encode(map[string]any{"ok": true, "text": "Check **the** reset handler."})
		})
		mux.HandleFunc("/api/herdr/branch", func(rw http.ResponseWriter, r *http.Request) {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			branches = append(branches, body)
			mu.Unlock()
			rw.Header().Set("Content-Type", "application/json")
			resp := map[string]any{"ok": true, "pane_id": "p1", "session_id": "new-branch-sid"}
			if body["mode"] == "before" {
				resp["text"] = "Check **the** reset handler."
			}
			_ = json.NewEncoder(rw).Encode(resp)
		})
	}
	hdcE2ERPC = func(method string, params map[string]any) {
		if method == "agent.prompt" {
			s, _ := params["text"].(string)
			mu.Lock()
			prompts = append(prompts, s)
			mu.Unlock()
		}
	}
	t.Cleanup(func() { hdcE2EFixture, hdcE2EMux, hdcE2ERPC = nil, nil, nil })

	e := hdcE2ESetup(t, false)
	tt := e.tt
	e.cur = "p2"
	tt.Frame()
	e.until(t, "multi-step transcript", func() bool { return tt.HasText("Updated") && tt.HasText("Worked for 1m 00s") })

	// Hover the reply before the tool call (a1): the turn is one message, so
	// it has no Copy/Reply/Retry/More bar of its own, only the turn's (a2).
	mid := e.find(t, "Checking the \uFFFCreset\uFFFC handler first.")
	tt.Move(mid.X+mid.W/2, mid.Y+mid.H/2)
	e.idle(400 * time.Millisecond)
	shot(t, tt, "hdc-card-align-mid-hover")
	// What's the chat's, not the sidebar's (its ··· is a More too).
	inChat := func(label string) []ui.Rect {
		var out []ui.Rect
		for _, r := range tt.FindAll(label) {
			if r.X >= mid.X-40 {
				out = append(out, r)
			}
		}
		return out
	}
	copies := inChat("Copy")
	if len(copies) != 2 {
		t.Fatalf("want 2 Copy buttons (u1, the turn's under a2), got %d", len(copies))
	}
	if copies[1].Y < mid.Y+mid.H {
		t.Fatalf("the turn's Copy at y=%v sits above a1's end %v", copies[1].Y, mid.Y+mid.H)
	}

	// Hover final assistant reply (a2) and click its More menu → Copy as Plain Text.
	r := e.find(t, "Worked for 1m 00s")
	tt.Move(r.X+r.W/2, r.Y-30)
	e.idle(400 * time.Millisecond)
	mores := inChat("More")
	if len(mores) != 2 {
		t.Fatalf("want 2 More buttons (u1, a2), got %d", len(mores))
	}
	a2More := mores[1]
	tt.ClickAt(a2More.X+a2More.W/2, a2More.Y+a2More.H/2)
	e.idle(400 * time.Millisecond)
	if err := tt.Click("Copy as Plain Text"); err != nil {
		t.Fatalf("Copy as Plain Text: %v; texts: %v", err, tt.Texts())
	}
	e.idle(200 * time.Millisecond)
	if got := tt.Clipboard(); !strings.Contains(got, "Checking the reset handler first.") || !strings.Contains(got, "Done! Updated isTurnTransition in Chat.tsx.") || strings.Contains(got, "**") || strings.Contains(got, "`") {
		t.Fatalf("plain clipboard = %q", got)
	}
	// Let the 800ms flash close the menu.
	e.idle(950 * time.Millisecond)

	// Click Retry on final assistant reply (a2): rewinds u1 (conversation only) and re-sends u1.
	tt.Move(r.X+r.W/2, r.Y-30)
	e.idle(400 * time.Millisecond)
	retries := inChat("Retry")
	if len(retries) != 2 {
		t.Fatalf("want 2 Retry buttons (u1, a2), got %d", len(retries))
	}
	a2Retry := retries[1]
	tt.ClickAt(a2Retry.X+a2Retry.W/2, a2Retry.Y+a2Retry.H/2)
	e.until(t, "assistant retry sent", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(rewinds) == 1 && len(prompts) == 1
	})
	mu.Lock()
	if g := rewinds[0]; g["pane_id"] != "p2" || g["message_id"] != "u1" || g["mode"] != "conversation" || prompts[0] != "Check **the** reset handler." {
		t.Fatalf("assistant retry rewind=%v prompt=%q", g, prompts[0])
	}
	mu.Unlock()

	// Click Reply on user bubble (u1): cites u1 into composer.
	u := e.find(t, "Check **the** reset handler.")
	tt.Move(u.X+u.W/2, u.Y+u.H/2)
	e.idle(400 * time.Millisecond)
	replies := inChat("Reply")
	// u1, a2, and the Retry's re-sent u1 while it is sending.
	if len(replies) < 2 {
		t.Fatalf("want Reply buttons on u1 and a2, got %d", len(replies))
	}
	u1Reply := replies[0]
	tt.ClickAt(u1Reply.X+u1Reply.W/2, u1Reply.Y+u1Reply.H/2)
	e.idle(300 * time.Millisecond)
	s := e.a.hdcSt()
	d := s.draft(s.key)
	if len(d.cites) != 1 || d.cites[0].ct.MessageID != "u1" || !strings.Contains(d.cites[0].ct.Text, "reset handler") {
		t.Fatalf("user Reply cite = %+v, want u1", d.cites)
	}

	// Open More menu on final assistant reply and click Create Branch.
	tt.Move(r.X+r.W/2, r.Y-30)
	e.idle(400 * time.Millisecond)
	mores = inChat("More")
	a2More = mores[1]
	tt.ClickAt(a2More.X+a2More.W/2, a2More.Y+a2More.H/2)
	e.idle(400 * time.Millisecond)
	if err := tt.Click("Create Branch"); err != nil {
		t.Fatalf("Create Branch: %v; texts: %v", err, tt.Texts())
	}
	e.until(t, "branch called", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(branches) == 1
	})
	mu.Lock()
	if g := branches[0]; g["pane_id"] != "p2" || g["message_id"] != "a2" || g["mode"] != "after" {
		t.Fatalf("branch body = %v", g)
	}
	mu.Unlock()
}
