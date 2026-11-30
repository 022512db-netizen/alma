//go:build e2e

package app

// Rewind: a sent message's "Rewind to here" opens the dialog with the ways
// back the host offers; choosing one posts it, and the message comes back
// in the composer. /rewind in the composer asks which message first.

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestE2EHdcRewind(t *testing.T) {
	var mu sync.Mutex
	var posts []map[string]string
	hdcE2EMux = func(mux *http.ServeMux) {
		w := func(rw http.ResponseWriter, v any) {
			rw.Header().Set("Content-Type", "application/json")
			json.NewEncoder(rw).Encode(v)
		}
		mux.HandleFunc("/api/herdr/rewind/points", func(rw http.ResponseWriter, r *http.Request) {
			w(rw, map[string]any{"supported": true, "conversation": true, "code": true, "agent": "claude", "points": []any{
				map[string]any{"id": "u1", "text": "Add a test for the reset broadcast.", "time": "2026-11-02T09:00:00Z", "code": true, "modes": []string{"both", "conversation", "code"}},
			}})
		})
		mux.HandleFunc("/api/herdr/rewind/preview", func(rw http.ResponseWriter, r *http.Request) {
			w(rw, map[string]any{"changes": map[string]any{"files": 3, "insertions": 42, "deletions": 7, "paths": []string{"src/lib/threadStateLedger.ts", "src/lib/threadStateLedger.test.ts"}}})
		})
		mux.HandleFunc("/api/herdr/rewind", func(rw http.ResponseWriter, r *http.Request) {
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			posts = append(posts, body)
			mu.Unlock()
			w(rw, map[string]any{"ok": true, "text": "Add a test for the reset broadcast.", "files": 0})
		})
	}
	t.Cleanup(func() { hdcE2EMux = nil })
	hdcE2EToasts = true
	t.Cleanup(func() { hdcE2EToasts = false })

	e := hdcE2ESetup(t, false)
	tt := e.tt
	e.cur = "p2"
	e.until(t, "idle transcript", func() bool { return tt.HasText("Add a test for the reset broadcast.") })

	// Hover the message for its actions, then Rewind to here.
	r := e.find(t, "Add a test for the reset broadcast.")
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	e.idle(400 * time.Millisecond)
	if err := tt.Click("Rewind to here"); err != nil {
		t.Fatalf("%v; texts: %v", err, tt.Texts())
	}
	e.until(t, "the dialog's modes", func() bool {
		return tt.HasText("Restore code and conversation") && tt.HasText("3 files go back")
	})
	shot(t, tt, "rewind-dialog-light")

	// ↓ to the conversation alone, Enter rewinds.
	tt.Key(0, ui.KeyDown)
	e.idle(200 * time.Millisecond)
	shot(t, tt, "rewind-dialog-chat-light")
	tt.Key(0, ui.KeyEnter)
	e.until(t, "the rewind posted", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(posts) == 1
	})
	mu.Lock()
	got := posts[0]
	mu.Unlock()
	if got["pane_id"] != "p2" || got["message_id"] != "u1" || got["mode"] != "conversation" {
		t.Fatalf("posted %v", got)
	}
	e.until(t, "the dialog closed", func() bool { return !tt.HasText("Restore code and conversation") })
	s := e.a.hdcSt()
	back := false
	for _, d := range s.drafts {
		if d.text == "Add a test for the reset broadcast." {
			back = true
		}
	}
	if !back {
		t.Fatal("the message isn't back in the composer")
	}
	shot(t, tt, "rewind-done-light")

	// /rewind asks which message.
	for _, d := range s.drafts {
		d.text, d.caret = "", 0
	}
	cr := e.find(t, "Attach files")
	tt.ClickAt(cr.X+200, cr.Y-25)
	e.idle(200 * time.Millisecond)
	tt.Type("/rewind")
	e.idle(300 * time.Millisecond)
	for i := 0; i < 2 && !s.rewind.open; i++ {
		tt.Key(0, ui.KeyEnter) // the first may take the "/" menu's pick
		e.idle(500 * time.Millisecond)
	}
	if !s.rewind.open || !s.rewind.picking {
		t.Fatalf("/rewind didn't open the picker; texts: %v", tt.Texts())
	}
	e.until(t, "the picker's list", func() bool { return len(s.rewind.info.Points) == 1 && !s.rewind.loading })
	shot(t, tt, "rewind-picker-light")
	tt.Key(0, ui.KeyEnter)
	e.until(t, "the chosen message's modes", func() bool { return tt.HasText("Restore code and conversation") })
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	e.idle(300 * time.Millisecond)
	if s.rewind.msg != "" || !s.rewind.open {
		t.Fatal("Back didn't go back to the list")
	}
	tt.Key(0, ui.KeyEscape)
	e.idle(500 * time.Millisecond)
	if s.rewind.open {
		t.Fatal("Esc didn't close the dialog")
	}
}
