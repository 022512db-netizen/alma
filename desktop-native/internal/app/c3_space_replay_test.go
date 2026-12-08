package app

import (
	"strings"
	"testing"
	"time"

	ui "github.com/egoist/mygo/ui"
)

// spaceReplayTester: a pane that takes text as herdr's terminal does
// (HandleInput + TextCaret), and the window's Space×7 replay.
func spaceReplayTester(t *testing.T, a *App, focusPane bool) (*ui.Tester, *string) {
	t.Helper()
	typed := new(string)
	focus := focusPane
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			g := ui.Box(c).Width(200).Height(100).Focusable().HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputText {
					*typed += ev.Text
					return true
				}
				return false
			})
			g.TextCaret(ui.Rect{W: 1, H: 16})
			if focus {
				focus = false
				g.Focus()
			}
		})
		a.cvSpaceShortcut(c)
	}, 400, 300)
	tt.Frame()
	return tt, typed
}

// Seven spaces typed into a terminal pane are the terminal's: the intro
// does not cover the window (X: @Orz_C).
func TestCvSpaceReplayStandsDownInTerminal(t *testing.T) {
	a := c3OnbSetup(t, map[string]any{"dismissed": true})
	a.cvApp().onb.decided = true
	tt, typed := spaceReplayTester(t, a, true)
	for range 10 {
		tt.Advance(100 * time.Millisecond)
		tt.TypeKey(0, ui.KeySpace, " ")
		tt.Frame()
	}
	if a.cvApp().onb.visible {
		t.Fatal("ten spaces typed into a terminal replayed the intro")
	}
	if *typed != strings.Repeat(" ", 10) {
		t.Fatalf("the terminal got %q, want ten spaces", *typed)
	}
}

// Off any text, Space×7 still replays it.
func TestCvSpaceReplayOffText(t *testing.T) {
	a := c3OnbSetup(t, map[string]any{"dismissed": true})
	a.cvApp().onb.decided = true
	tt, _ := spaceReplayTester(t, a, false)
	for range 7 {
		tt.Advance(100 * time.Millisecond)
		tt.Key(0, ui.KeySpace)
		tt.Frame()
	}
	if !a.cvApp().onb.visible {
		t.Fatal("Space×7 off any text did not replay the intro")
	}
}
