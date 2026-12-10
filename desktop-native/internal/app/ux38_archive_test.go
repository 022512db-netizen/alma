package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx38ArchiveHides(t *testing.T) {
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}}
	meta, _ := json.Marshal(map[string]any{"gtdStatus": "next"})
	a.threads = []api.Thread{{ID: "x", Title: "X", Metadata: meta}, {ID: "y", Title: "Y"}}
	a.ux38Archive("x")
	if !ux38Archived(a.threadByID("x")) {
		t.Fatal("not archived")
	}
	a.sidebarMode = "chrono"
	if v := a.sbVisible(); len(v) != 1 || a.threads[v[0]].ID != "y" {
		t.Fatalf("visible %v", v)
	}
	if l := a.ux38List(); len(l) != 1 || l[0].ID != "x" {
		t.Fatalf("list %v", l)
	}
	a.sidebarMode = "gtd"
	if v := a.sbVisible(); len(v) != 2 {
		t.Fatalf("gtd keeps archived: %v", v)
	}
	a.ux38Revive("x")
	if got := sbThreadMeta(a.threadByID("x")).GtdStatus; got != "next" {
		t.Fatalf("restored to %q", got)
	}
	a.generating["y"] = true
	a.ux38Archive("y")
	if ux38Archived(a.threadByID("y")) {
		t.Fatal("a running thread was archived")
	}
}

// A row's hover Archive archives it in one click, beside Snooze and
// Delete, in the list and in the project sidebar (Discord: xiaoyumuxi).
func TestUx38RowArchiveButton(t *testing.T) {
	for _, mode := range []string{"chrono", "project"} {
		a, _ := liveApp()
		a.sidebarMode = mode
		now := time.Now().UTC().Format(time.RFC3339)
		a.threads = append(a.threads, api.Thread{ID: "t2", Title: "Second thread", UpdatedAt: now})
		a.goneThreads = map[string]bool{}
		tt := ui.NewTester(a.View, 1100, 760)
		frames := func() {
			for i := 0; i < 20; i++ {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
		}
		frames()
		r := tt.FindAll("Second thread")
		if len(r) == 0 {
			t.Fatalf("%s: no row; texts %v", mode, tt.Texts())
		}
		tt.Move(r[0].X+r[0].W/2, r[0].Y+r[0].H/2)
		frames()
		b := tt.FindAll("Archive")
		if len(b) != 1 {
			t.Fatalf("%s: %d Archive buttons under the pointer", mode, len(b))
		}
		tt.ClickAt(b[0].X+b[0].W/2, b[0].Y+b[0].H/2)
		frames()
		if !ux38Archived(a.threadByID("t2")) {
			t.Fatalf("%s: the row's Archive did not archive it", mode)
		}
		if a.current == "t2" {
			t.Fatalf("%s: the click opened the thread too", mode)
		}
	}
}
