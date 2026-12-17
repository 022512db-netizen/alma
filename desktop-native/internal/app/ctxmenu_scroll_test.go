package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMrCtxClampY(t *testing.T) {
	cases := []struct {
		name       string
		wh, y, h   float32
		want       float32
	}{
		{"fits", 800, 100, 200, 100},
		{"shifts up at bottom", 800, 700, 200, 600},
		{"clamps negative top", 800, -24, 200, 0},
		{"clamped height gets symmetric pad", 500, 300, 500 - 2*mrCtxPad, mrCtxPad},
		{"clamped height from top gets symmetric pad", 500, 0, 500 - 2*mrCtxPad, mrCtxPad},
		{"unmeasured height unchanged", 500, 300, 0, 300},
		{"zero window unchanged", 0, 300, 200, 300},
		{"taller than window clamps to zero", 100, 50, 200, 0},
	}
	for _, tc := range cases {
		if got := mrCtxClampY(tc.wh, tc.y, tc.h); got != tc.want {
			t.Errorf("%s: mrCtxClampY(%v, %v, %v) = %v, want %v", tc.name, tc.wh, tc.y, tc.h, got, tc.want)
		}
	}
}

func TestThreadContextMenuClampsAndScrollsInShortWindow(t *testing.T) {
	oldBars := ui.ScrollbarsOnScroll
	ui.ScrollbarsOnScroll = false // Windows behavior: scrollbar appears on hover when overflowing
	defer func() { ui.ScrollbarsOnScroll = oldBars }()

	a, _ := liveApp()
	a.sidebarMode = "gtd" // full thread context menu (~18 items)
	const wh float32 = 300
	tt := ui.NewTester(a.View, 1280, int(wh))
	tt.Frame()
	a.sbOpenMenu("t1", 80, 220)
	for range 6 {
		tt.Frame()
		tt.Advance(100 * time.Millisecond)
	}
	tt.Frame()

	firstBefore, ok := tt.Find("Select Mode")
	if !ok {
		firstBefore, ok = tt.Find("Find in Chat")
	}
	if !ok {
		firstBefore, ok = tt.Find("Rename")
	}
	if !ok {
		t.Fatalf("expected top context menu item, got %v", tt.Texts())
	}
	if firstBefore.Y < mrCtxPad {
		t.Fatalf("top menu item Y=%v, expected >= %v (symmetric top pad)", firstBefore.Y, mrCtxPad)
	}

	// Before scrolling, Delete must be clipped away (empty visible rect) or absent.
	if delBefore, found := tt.Find("Delete"); found && delBefore.W > 0 && delBefore.H > 0 {
		t.Fatalf("expected Delete to be clipped off-screen before scrolling in wh=%v, got %+v", wh, delBefore)
	}

	// Hover inside the menu and scroll down with a notched wheel (as on Windows).
	mx, my := firstBefore.X+20, firstBefore.Y+20
	tt.Move(mx, my)
	tt.Frame()
	for range 12 {
		tt.Wheel(mx, my, 0, 120)
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}

	del, ok := tt.Find("Delete")
	if !ok || del.W <= 0 || del.H <= 0 {
		t.Fatalf("expected visible bottom item Delete after scrolling menu, got ok=%v rect=%+v", ok, del)
	}
	if del.Y+del.H > wh-mrCtxPad+1 {
		t.Fatalf("Delete item still overflows window after scrolling: rect=%+v wh=%v", del, wh)
	}
	if del.Y < mrCtxPad-1 {
		t.Fatalf("Delete item scrolled above top edge: rect=%+v", del)
	}

	// Top item should now be scrolled upward or clipped out of view.
	if firstAfter, found := tt.Find("Select Mode"); found && firstAfter.W > 0 && firstAfter.H > 0 && firstAfter.Y >= firstBefore.Y-50 {
		t.Fatalf("top item did not scroll upward: before=%+v after=%+v", firstBefore, firstAfter)
	}
}

func TestThreadContextMenuKeyboardFocusPreserved(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	a.sidebarShown = true
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for range 3 {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	for i := 0; i < 3 && !a.f6.inSide; i++ {
		tt.Key(0, ui.KeyF6)
		frames()
	}
	tt.Key(ui.Shift, ui.KeyF10)
	frames()
	if !tt.Focused("Find in chat") {
		t.Fatal("first menu item did not receive keyboard focus after Shift+F10")
	}
	tt.Key(0, ui.KeyDown)
	frames()
	if !tt.Focused("Rename") {
		t.Fatal("Down arrow did not move focus to Rename inside scrollable context menu")
	}
}
