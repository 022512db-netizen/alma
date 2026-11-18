package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// A thread working in the background folds into a closed Working group;
// the open one stays where it is, one asking for an approval stays out,
// and one that stops comes back after the hold (T3Code's inbox).
func TestSidebarWorkingFold(t *testing.T) {
	defer func() { inbox = inboxState{} }()
	defer func(w func(*App, string) (int, int)) { sbWaitingCounts = w }(sbWaitingCounts)
	inbox = inboxState{}
	a, _ := liveApp()
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads,
		api.Thread{ID: "bg", Title: "Background refactor", UpdatedAt: now},
		api.Thread{ID: "ask", Title: "Needs approval", UpdatedAt: now},
		api.Thread{ID: "idle", Title: "Idle chat", UpdatedAt: now})
	a.generating["t1"], a.generating["bg"], a.generating["ask"] = true, true, true
	sbWaitingCounts = func(_ *App, id string) (int, int) {
		if id == "ask" {
			return 1, 0
		}
		return 0, 0
	}
	a.sidebarShown = true
	a.sbTouch()
	tt := ui.NewTester(a.View, 1200, 800)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	hdr, ok := tt.Find("Working")
	if !ok {
		t.Fatal("no Working group")
	}
	if tt.HasText("Background refactor") {
		t.Fatal("the background thread is still a row in the list")
	}
	for _, s := range []string{"Hello", "Needs approval", "Idle chat"} {
		if !tt.HasText(s) {
			t.Fatalf("%q folded away", s)
		}
	}
	tt.ClickAt(hdr.X+hdr.W/2, hdr.Y+hdr.H/2)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Background refactor") {
		t.Fatal("opening Working doesn't show its thread")
	}
	inbox.open = false
	delete(a.generating, "bg") // its run ended
	tt.Frame()
	if tt.HasText("Background refactor") {
		t.Fatal("a thread that just stopped left at once (no hold)")
	}
	inbox.held["bg"] = time.Now().Add(-time.Millisecond) // the hold ran out
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Background refactor") {
		t.Fatalf("a finished thread didn't come back to the list (held %v folded %v)", inbox.held, inbox.folded)
	}
	if len(inbox.work) != 0 {
		t.Fatal("the Working group outlived its last thread")
	}
}
