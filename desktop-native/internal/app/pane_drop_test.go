package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A file dropped on the conversation, not only on the composer, attaches
// to the composer (Discord: Been — dragging from Explorer into Alma).
func TestPaneDropAttachesToComposer(t *testing.T) {
	a, _ := findSeed(4)
	a.defaultModel = "p:m"
	if a.pickModel() == "" {
		t.Fatal("fixture has no model")
	}
	tt := ui.NewTester(a.View, 1200, 800)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(3)
	fp := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(fp, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Over the messages, well above the composer: the drag is taken and
	// the composer shows it would take the drop.
	tt.DragFiles(700, 250)
	frames(1)
	if !a.cmp.paneDrop {
		t.Fatal("a file dragged over the conversation is not taken")
	}
	if !tt.DropFiles(700, 250, fp) {
		t.Fatal("the conversation refused the drop")
	}
	key := a.current
	deadline := time.Now().Add(3 * time.Second)
	for len(a.cmp.atts[key]) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		frames(1)
	}
	if got := a.cmp.atts[key]; len(got) != 1 || got[0].name != "notes.txt" {
		t.Fatalf("attachments = %v, want notes.txt", got)
	}
	frames(1)
	if a.cmp.paneDrop {
		t.Fatal("the drop cue stayed after the drop")
	}
}
