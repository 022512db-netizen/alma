package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A click on a sidebar row that a thread arriving above it just slid under
// the pointer does not open it; once the rows have stood still for a
// moment it does (T3Code #23517).
func TestUx21ShiftGuard(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	a.threads = []api.Thread{
		{ID: "t1", Title: "Hello", UpdatedAt: at(0)},
		{ID: "ta", Title: "Alpha", UpdatedAt: at(time.Minute)},
		{ID: "tb", Title: "Bravo", UpdatedAt: at(2 * time.Minute)},
		{ID: "tc", Title: "Charlie", UpdatedAt: at(3 * time.Minute)},
	}
	for _, th := range a.threads {
		a.state(th.ID).data = &api.ThreadWithMessages{Thread: th}
	}
	tt := ui.NewTester(a.View, 1200, 800)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(3)
	r, ok := tt.Find("Bravo")
	if !ok {
		t.Fatalf("texts %q", tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Move(x, y)
	frames(2)
	// Charlie gets a reply: it goes to the top, Alpha slides down under
	// the pointer.
	a.threads = append([]api.Thread{{ID: "tc", Title: "Charlie", UpdatedAt: now.Add(time.Second).Format(time.RFC3339)}}, a.threads[:3]...)
	a.sbTouch()
	frames(3)
	tt.ClickAt(x, y)
	frames(2)
	if a.current != "t1" {
		t.Errorf("a click on the row that just slid under the pointer opened %q", a.current)
	}
	frames(40) // 640ms
	tt.ClickAt(x, y)
	frames(2)
	if a.current == "t1" {
		t.Error("a click once the rows stood still opened nothing")
	}
	// Moves the user caused, as sending a message, are theirs: the next
	// click is aimed at where the rows went.
	a.navigate("tc")
	frames(40)
	a.ux21OwnMove()
	frames(1)
	a.threads = append([]api.Thread{a.threads[3]}, a.threads[:3]...)
	a.sbTouch()
	frames(3)
	tt.ClickAt(x, y)
	frames(2)
	if a.current != "t1" { // Bravo's place is Hello's now
		t.Errorf("a click after the user's own move opened %q", a.current)
	}
}
