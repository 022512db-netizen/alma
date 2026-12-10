package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The Terminal tab's clipboard keys on Windows and Linux (Discord: tangcuyu).
func TestArtTermClipKey(t *testing.T) {
	old := hdtCtrlCopies
	t.Cleanup(func() { hdtCtrlCopies = old })
	key := func(k ui.Key, mods ui.Modifiers) ui.InputEvent {
		return ui.InputEvent{Kind: ui.InputKeyDown, Key: k, Mods: mods}
	}
	hdtCtrlCopies = true
	st, ss := &artTermState{}, &artTermSession{}

	if !artTermClipKey(st, ss, key(ui.KeyV, ui.Ctrl|ui.Shift)) || !st.pasteReq {
		t.Fatal("Ctrl+Shift+V should paste")
	}
	if artTermClipKey(st, ss, key(ui.KeyC, ui.Ctrl)) {
		t.Fatal("Ctrl+C with no selection is ^C, the program's")
	}
	if !artTermClipKey(st, ss, key(ui.KeyC, ui.Ctrl|ui.Shift)) || st.copyReq {
		t.Fatal("Ctrl+Shift+C is taken, and copies nothing with no selection")
	}
	ss.sel = artTermSel{on: true, a: [2]int{0, 0}, b: [2]int{0, 3}}
	if !artTermClipKey(st, ss, key(ui.KeyC, ui.Ctrl)) || !st.copyReq || !st.copyClear {
		t.Fatal("Ctrl+C with a selection copies it and lets go")
	}
	st.copyReq, st.copyClear = false, false
	if !artTermClipKey(st, ss, ui.InputEvent{Kind: ui.InputKeyDown, PhysicalKey: ui.KeyC, Mods: ui.Ctrl | ui.Shift}) || !st.copyReq {
		t.Fatal("a non-Latin layout copies by the key where C is")
	}
	if artTermClipKey(st, ss, key(ui.KeyV, ui.Ctrl)) {
		t.Fatal("Ctrl+V stays the program's ^V")
	}

	hdtCtrlCopies = false
	st = &artTermState{}
	if artTermClipKey(st, ss, key(ui.KeyC, ui.Ctrl)) || artTermClipKey(st, ss, key(ui.KeyV, ui.Ctrl|ui.Shift)) {
		t.Fatal("on macOS Ctrl keys are the program's; Command+C/V come from the Edit menu")
	}
}

// A selection is always seen on the app's background.
func TestTermSelOn(t *testing.T) {
	fg := ui.Hex("#dcdfe4")
	if got := termSelOn(ui.Hex("#3e4451"), ui.Hex("#282c34"), fg); got != ui.Hex("#3e4451") {
		t.Fatalf("a scheme selection that shows is kept, got %v", got)
	}
	for _, bg := range []ui.Color{ui.Hex("#3e4451"), ui.Hex("#40465a"), ui.Hex("#ffffff")} {
		f := fg
		if bg == ui.Hex("#ffffff") {
			f = ui.Hex("#1a1a1a")
		}
		if sel := termSelOn(ui.Hex("#3e4451"), bg, f); termRatio(sel, bg) < 1.2 {
			t.Fatalf("selection on %v does not show: %v", bg, sel)
		}
	}
}
