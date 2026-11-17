package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Several folders dropped on the sidebar are each added, a plain file
// among them passed over, and the toast names what was added; files
// alone are told only folders count.
func TestUx23ProjectDrop(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	a := New() // no client: the adds themselves go nowhere
	dir := t.TempDir()
	one, two := filepath.Join(dir, "orbit"), filepath.Join(dir, "comet")
	file := filepath.Join(dir, "notes.txt")
	os.Mkdir(one, 0o755)
	os.Mkdir(two, 0o755)
	os.WriteFile(file, nil, 0o644)

	a.w8AddProjectDirs([]string{file})
	if len(a.toasts) != 1 || !strings.Contains(a.toasts[0].title, "Only folders") {
		t.Fatalf("a plain file: toasts %+v", a.toasts)
	}
	a.toasts = nil
	a.w8AddProjectDirs([]string{one, file, two + string(filepath.Separator)})
	if len(a.toasts) != 1 {
		t.Fatalf("%d toasts", len(a.toasts))
	}
	if s := a.toasts[0].title; !strings.Contains(s, "orbit, comet") || strings.Contains(s, "notes") {
		t.Fatalf("toast %q", s)
	}
}

// The whole Project sidebar takes a drop: files dragged over it show the
// overlay (gone once they leave), and a folder dropped low on the card,
// below the list, is added.
func TestUx23SidebarDropOverlay(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	a, _ := liveApp()
	a.sidebarMode = "project"
	tt := ui.NewTester(a.View, 1100, 720)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(4)
	const label = "Drop folders to add projects"
	if tt.HasText(label) {
		t.Fatal("the overlay shows with nothing dragged")
	}
	tt.DragFiles(120, 680)
	frames(4)
	if !tt.HasText(label) {
		t.Fatalf("files over the sidebar: no overlay in %q", tt.Texts())
	}
	tt.DragFiles(700, 300) // over the conversation
	frames(20)
	if tt.HasText(label) {
		t.Fatal("the overlay stays once the files left the sidebar")
	}
	dir := filepath.Join(t.TempDir(), "orbit")
	os.Mkdir(dir, 0o755)
	if !tt.DropFiles(120, 680, dir) {
		t.Fatal("the sidebar didn't take the drop")
	}
	frames(2)
	if len(a.toasts) == 0 || !strings.Contains(a.toasts[len(a.toasts)-1].title, "orbit") {
		t.Fatalf("dropped folder: toasts %+v", a.toasts)
	}
}
