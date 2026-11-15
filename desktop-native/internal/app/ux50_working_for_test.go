package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The hover card says how long a turn seen starting has been working, and
// forgets it when the turn ends.
func TestUx50WorkingFor(t *testing.T) {
	a, _ := liveApp()
	a.handleEvent(ev("thread_generating", map[string]any{"id": "x", "isGenerating": true}))
	at, ok := ux50Since["x"]
	if !ok {
		t.Fatal("no start")
	}
	th := &api.Thread{ID: "x", IsGenerating: true}
	ls := a.ux29Lines(th, at.Add(65*time.Second))
	if got := ls[len(ls)-1].text; got != "Working for 1m 05s" {
		t.Fatalf("line %q", got)
	}
	// Still generating: the start stays.
	a.handleEvent(ev("thread_generating", map[string]any{"id": "x", "isGenerating": true}))
	if ux50Since["x"] != at {
		t.Fatal("start moved")
	}
	a.handleEvent(ev("thread_generating", map[string]any{"id": "x", "isGenerating": false}))
	if _, ok := ux50Since["x"]; ok {
		t.Fatal("start kept after the turn")
	}
}
