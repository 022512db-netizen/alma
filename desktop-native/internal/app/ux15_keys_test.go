package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// T3Code's keys: ⌘K toggles the palette, ⌘⇧[ / ⌘⇧] step through the
// threads, ⌘⇧M opens the model menu, and ⌘Z, away from text, takes back
// a delete while its toast offers Undo.
func TestUx15Keys(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads, api.Thread{ID: "t2", Title: "Second", UpdatedAt: now}, api.Thread{ID: "t3", Title: "Third", UpdatedAt: now})
	a.goneThreads = map[string]bool{}
	tt := ui.NewTester(a.View, 1100, 760)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()

	tt.Key(ui.Cmd, ui.KeyK)
	frames()
	if !a.pal.open {
		t.Fatal("⌘K did not open the palette")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	frames()
	if a.pal.open {
		t.Fatal("⌘K again did not close it")
	}

	from := a.current
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	frames()
	if a.current == from {
		t.Fatal("⌘⇧] stayed on the thread")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketLeft)
	frames()
	if a.current != from {
		t.Fatalf("⌘⇧[ went to %q, want %q", a.current, from)
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	frames()
	if !a.cmp.modelOpen {
		t.Fatal("⌘⇧M did not open the model menu")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	frames()
	if a.cmp.modelOpen {
		t.Fatal("⌘⇧M again did not close it")
	}

	a.deleteThread("t3")
	frames()
	if a.threadByID("t3") != nil || !a.goneThreads["t3"] || a.ux15Undoable() == nil {
		t.Fatal("no pending delete")
	}
	if err := tt.Click("Hello"); err != nil { // away from the composer
		t.Fatal(err)
	}
	frames()
	tt.Key(ui.Cmd, ui.KeyZ)
	frames()
	if a.goneThreads["t3"] { // the list comes back from the server
		t.Fatal("⌘Z did not take the delete back")
	}
	if a.ux15Undoable() != nil {
		t.Fatal("the toast still offers Undo")
	}
}
