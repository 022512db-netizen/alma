package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestUx29Card: a row rested on shows its thread's card — the title, the
// model, and that it failed.
func TestUx29Card(t *testing.T) {
	a, _ := liveApp()
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads, api.Thread{ID: "t2", Title: "Second thread", Model: "acme:wolf-9", UpdatedAt: now})
	a.goneThreads = map[string]bool{}
	tt := ui.NewTester(a.View, 1100, 760)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(20)
	if tt.HasText("wolf-9") {
		t.Fatal("card before hover")
	}
	r, ok := tt.Find("Second thread")
	if !ok {
		t.Fatalf("no row: %v", tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	frames(60) // the tip's 0.6s rest
	if !tt.HasText("wolf-9") {
		t.Fatalf("no card: %v", tt.Texts())
	}
}

func TestUx29Lines(t *testing.T) {
	a, _ := liveApp()
	th := &api.Thread{ID: "x", Model: "p:m1", IsGenerating: true}
	ls := a.ux29Lines(th, time.Now())
	if len(ls) != 2 || ls[0].text != "m1" || ls[1].text != "Working" {
		t.Fatalf("lines %+v", ls)
	}
}
