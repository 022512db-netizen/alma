package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The gallery window's text-selection menu (main.ts setupContextMenu on
// galleryWin): the page's text can be selected, and a right-click on a
// selection offers Copy.
func TestC3GallerySelectionMenu(t *testing.T) {
	pe, pl := ui.EditMenu, ui.LinkMenu
	t.Cleanup(func() { ui.EditMenu, ui.LinkMenu = pe, pl })
	menusContextMenu()

	a := New()
	defer a.Close()
	g := &a.gw().gal
	const msg = "Failed to load images: boom"
	*g = gwGal{err: msg}
	gt := ui.NewTester(a.gwGalleryView, 1200, 800)
	gt.Frame()
	r, ok := gt.Find(msg)
	if !ok {
		t.Fatalf("no error text: %q", gt.Texts())
	}
	y := r.Y + r.H/2
	// No selection: no menu.
	gt.RightClickAt(r.X+r.W/2, y)
	gt.Frame()
	if got := gt.Menu(); len(got) != 0 {
		t.Fatalf("menu without a selection: %q", got)
	}
	gt.CloseMenu()
	// Drag across the text, then right-click the selection.
	gt.Press(r.X+1, y)
	gt.Move(r.X+r.W/2, y)
	gt.Move(r.X+r.W-1, y)
	gt.Release(r.X+r.W-1, y)
	gt.Frame()
	gt.RightClickAt(r.X+r.W/2, y)
	gt.Frame()
	got := gt.Menu()
	if !slices.Equal(got, []string{"Copy"}) {
		t.Fatalf("menu on the selection: %q", got)
	}
	if err := gt.ChooseMenuItem("Copy"); err != nil {
		t.Fatal(err)
	}
	gt.Frame()
	if c := gt.Clipboard(); c == "" || !slices.Contains([]string{msg, msg[:len(msg)-1], msg[1:]}, c) {
		t.Fatalf("copied %q", c)
	}
}
