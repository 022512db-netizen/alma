package app

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// pmwFake is the popup window as the tests see it: the calls the main
// window made, and a Tester drawing its content at the size placed.
type pmwFake struct {
	places      []mygo.Rectangle
	shows       int
	hides       int
	invalidates int
	tt          *ui.Tester
}

func (f *pmwFake) Place(r mygo.Rectangle) {
	f.places = append(f.places, r)
	if f.tt != nil {
		f.tt.SetSize(r.Width, r.Height)
	}
}
func (f *pmwFake) Show()       { f.shows++ }
func (f *pmwFake) Hide()       { f.hides++ }
func (f *pmwFake) Invalidate() { f.invalidates++ }

func TestPmwUsePopup(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "ALMA_FORCE_INAPP_MORE_MENU" {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct {
		goos, force string
		want        bool
	}{
		{"darwin", "", true},
		{"darwin", "0", true},
		{"darwin", "1", false},
		{"windows", "", false},
		{"linux", "", false},
	} {
		if got := pmwUsePopup(c.goos, env(c.force)); got != c.want {
			t.Errorf("%s ALMA_FORCE_INAPP_MORE_MENU=%q: popup %v", c.goos, c.force, got)
		}
	}
	// Headless (no window) the bubble stays in the window.
	if (&App{}).pmwHost() != nil {
		t.Fatal("a headless App made a popup window")
	}
}

func TestPmwGeometry(t *testing.T) {
	trig := ui.Rect{X: 15.625, Y: 781.625, W: 22.75, H: 22.75}
	r := pmwGeometry(trig, 1280, 220, 300, 1)
	// 16px gutters, 16 above and 13 below the bubble.
	if r.Width != 252 || r.Height != 329 {
		t.Fatalf("size %dx%d", r.Width, r.Height)
	}
	// The bottom sits on the button's top: the arrow's tip is GAP above it.
	if r.Y+r.Height != 782 {
		t.Fatalf("bottom %d", r.Y+r.Height)
	}
	// Centred on the button (x 27) it would start at -99: clamped to the
	// owner's left, the gutter sticking out up to 12px.
	if r.X != -12 {
		t.Fatalf("x %d", r.X)
	}
	// Room on both sides: centred.
	mid := pmwGeometry(ui.Rect{X: 600, Y: 400, W: 20, H: 20}, 1280, 220, 300, 1)
	if mid.X != 610-126 {
		t.Fatalf("centred x %d", mid.X)
	}
	// Near the right edge: kept inside.
	right := pmwGeometry(ui.Rect{X: 1260, Y: 400, W: 20, H: 20}, 1280, 220, 300, 1)
	if right.X+right.Width != 1280+12 {
		t.Fatalf("right edge %d", right.X+right.Width)
	}
	// The arrow under the button's centre, at least 8px into the bubble.
	if al := pmwArrowLeft(trig, -12, 220, 1); al != 27-(-12)-16-8 {
		t.Fatalf("arrow %v", al)
	}
	if al := pmwArrowLeft(ui.Rect{X: 0, W: 2}, 0, 220, 1); al != 8 {
		t.Fatalf("arrow clamp %v", al)
	}
}

// TestPmwZoomedWindow is the Discord report (deentu): with the main
// window zoomed (ui.fontSize above 13, or the View menu's zoom), the
// popup sat far above the ··· button, the sidebar's rows showing between
// them. The button's Bounds are the zoomed content's, the popup is placed
// in window DIPs: its bottom must still be on the button's top, and the
// popup zoomed as the main window is, sized to its zoomed bubble.
func TestPmwZoomedWindow(t *testing.T) {
	a, main, f := pmwSetup(t)
	a.settingsTree = map[string]any{"ui": map[string]any{"fontSize": float64(uiSFontSizeDefault) * 1.25}}
	main.Frame()
	z := float32(1.25 * fa6ZoomLevel())
	pmwOpen(t, a, main, f)
	b, ok := main.Find("More") // the window's DIPs
	if !ok {
		t.Fatal("no More button")
	}
	last := f.places[len(f.places)-1]
	if bottom := last.Y + last.Height; bottom < int(b.Y)-1 || bottom > int(b.Y)+1 {
		t.Fatalf("popup bottom %d, button top %v (zoom %v): %+v", bottom, b.Y, z, f.places)
	}
	bh := a.menus.pmw.bubH
	if want := int(math.Ceil(float64((float32(math.Ceil(float64(bh))) + pmwPadTop + pmwPadBottom) * z))); last.Height != want {
		t.Fatalf("height %d for bubble %v at zoom %v, want %d", last.Height, bh, z, want)
	}
	// The popup draws its bubble zoomed, filling the window down to the
	// arrow: not a run of sidebar rows between it and the button.
	g, ok := f.tt.Find("Settings")
	if !ok {
		t.Fatalf("popup texts %v", f.tt.Texts())
	}
	if g.H < float32(pmItemH)*z-1 {
		t.Fatalf("Settings row %v tall: the popup is not zoomed (%v)", g.H, z)
	}
	if room := float32(last.Height) - (g.Y + g.H); room > 120*z {
		t.Fatalf("%v DIPs between Settings and the window's bottom", room)
	}
}

func pmwSetup(t *testing.T) (*App, *ui.Tester, *pmwFake) {
	t.Helper()
	a, _ := liveApp()
	a.menus.extLoaded = true // localStorage is the user's
	f := &pmwFake{}
	a.menus.pmw.host = f
	main := ui.NewTester(a.View, 1280, 820)
	f.tt = ui.NewTester(a.pmwView, 280, 440)
	main.Frame()
	return a, main, f
}

func pmwOpen(t *testing.T, a *App, main *ui.Tester, f *pmwFake) {
	t.Helper()
	if err := main.Click("More"); err != nil {
		t.Fatal(err)
	}
	main.Frame()
	if !a.menus.open {
		t.Fatal("the menu did not open")
	}
	f.tt.Frame()
	pmwAdvance(main, f, time.Second) // the fade in
}

// pmwAdvance moves both windows' clocks: the close the main window
// schedules is due on the popup's too, as on the wall clock they share.
func pmwAdvance(main *ui.Tester, f *pmwFake, d time.Duration) {
	main.Advance(d)
	f.tt.Frame() // what the main window changed (Invalidate)
	f.tt.Advance(d)
	f.tt.Frame()
}

func TestPmwOpensInItsWindow(t *testing.T) {
	a, main, f := pmwSetup(t)
	b, ok := main.Find("More")
	if !ok {
		t.Fatal("no More button")
	}
	main.Move(b.X+b.W/2, b.Y+b.H/2) // hover opens it
	main.Frame()
	if !a.menus.open || f.shows != 1 || len(f.places) == 0 {
		t.Fatalf("open %v, shows %d, places %d", a.menus.open, f.shows, len(f.places))
	}
	// The main window draws no bubble: the items are the popup's.
	if main.HasText("Gallery") {
		t.Fatal("the main window drew the menu")
	}
	f.tt.Frame()
	pmwAdvance(main, f, time.Second) // the fade in
	if !f.tt.HasText("Gallery") || !f.tt.HasText("Settings") {
		t.Fatalf("popup texts %v", f.tt.Texts())
	}
	// The measured bubble sizes the window, above the button.
	last := f.places[len(f.places)-1]
	if last.Height == pmwDefaultH+pmwPadTop+pmwPadBottom {
		t.Fatalf("not sized to the bubble: %+v", f.places)
	}
	if last.Y+last.Height != int(b.Y+0.5) {
		t.Fatalf("window %+v, button %+v", last, b)
	}
	if lb := a.menus.pmw.bubH; lb <= 0 || int(lb+0.99)+pmwPadTop+pmwPadBottom != last.Height {
		t.Fatalf("bubble %v, window %+v", lb, last)
	}

	// Leaving the button schedules the close; entering the popup
	// cancels it.
	main.Move(700, 400)
	main.Frame()
	if a.menus.closeAt.IsZero() {
		t.Fatal("leaving the button scheduled no close")
	}
	f.tt.Move(pmwPadX+40, pmwPadTop+40)
	f.tt.Frame()
	if !a.menus.closeAt.IsZero() {
		t.Fatal("entering the popup did not cancel the close")
	}
	pmwAdvance(main, f, time.Second)
	main.Frame()
	if !a.menus.open {
		t.Fatal("closed while the pointer is on the popup")
	}
	// Leaving the popup closes it 300ms later.
	f.tt.Move(1, 1)
	f.tt.Frame()
	if a.menus.closeAt.IsZero() {
		t.Fatal("leaving the popup scheduled no close")
	}
	pmwAdvance(main, f, 400*time.Millisecond)
	f.tt.Frame()
	if a.menus.open {
		t.Fatal("the scheduled close did not run")
	}
	pmwAdvance(main, f, time.Second)
	f.tt.Frame()
	if f.hides != 1 {
		t.Fatalf("hides %d after the close", f.hides)
	}
}

// TestPmwStrayButtonLeaveKeepsIt: moving fast over the popup, the main
// window saw the pointer pass over the ··· button under it (a mouse-moved
// event read in the wrong window), and that leave closed the menu 300ms
// later with the pointer still on it: the popup's hover never changed, so
// nothing cancelled the close.
func TestPmwStrayButtonLeaveKeepsIt(t *testing.T) {
	a, main, f := pmwSetup(t)
	pmwOpen(t, a, main, f)
	b, ok := main.Find("More")
	if !ok {
		t.Fatal("no More button")
	}
	g, ok := f.tt.Find("Gallery")
	if !ok {
		t.Fatal("no Gallery item")
	}
	main.Move(700, 400)
	main.Frame()
	f.tt.Move(g.X+g.W/2, g.Y+g.H/2)
	f.tt.Frame()
	pmwAdvance(main, f, time.Second)
	if !a.menus.open || !a.menus.bubHover {
		t.Fatalf("open %v, bubble hovered %v", a.menus.open, a.menus.bubHover)
	}
	// The stray pass over the button, while the popup is still hovered.
	main.Move(b.X+b.W/2, b.Y+b.H/2)
	main.Frame()
	main.Move(700, 400)
	main.Frame()
	pmwAdvance(main, f, time.Second)
	main.Frame()
	if !a.menus.open {
		t.Fatal("a leave of the button closed the menu with the pointer on it")
	}
	// Leaving the popup still closes it.
	f.tt.Move(1, 1)
	f.tt.Frame()
	pmwAdvance(main, f, 400*time.Millisecond)
	f.tt.Frame()
	if a.menus.open {
		t.Fatal("leaving the popup no longer closes it")
	}
}

func TestPmwItemClosesIt(t *testing.T) {
	a, main, f := pmwSetup(t)
	ran := false
	old := palHooks["open-references"]
	palHooks["open-references"] = func(*App) { ran = true }
	t.Cleanup(func() { palHooks["open-references"] = old })
	pmwOpen(t, a, main, f)
	if err := f.tt.Click("References"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if !ran || a.menus.open {
		t.Fatalf("item ran %v, open %v", ran, a.menus.open)
	}
	// moreMenuWin.hide(): it hides at once, with no fade (m1_pmw.go).
	if f.hides != 1 {
		t.Fatalf("hides %d", f.hides)
	}
	// The ··· button shows it closed.
	main.Frame()
	if a.menus.pmw.was {
		t.Fatal("the main window still sees it open")
	}
	// It opens again in the same window.
	pmwOpen(t, a, main, f)
	if f.shows != 2 {
		t.Fatalf("shows %d", f.shows)
	}
}

func TestPmwOutsidePressEscapeAndBlur(t *testing.T) {
	a, main, f := pmwSetup(t)
	pmwOpen(t, a, main, f)
	main.ClickAt(700, 400) // a press elsewhere in the main window
	main.Frame()
	if a.menus.open {
		t.Fatal("an outside press left it open")
	}

	pmwOpen(t, a, main, f)
	main.Key(0, ui.KeyEscape)
	main.Frame()
	if a.menus.open {
		t.Fatal("Escape left it open")
	}

	pmwOpen(t, a, main, f)
	a.pmwDismiss() // the main window or the popup lost the keyboard
	if a.menus.open {
		t.Fatal("blur left it open")
	}
	// A press on the popup's transparent gutter closes it too.
	pmwOpen(t, a, main, f)
	f.tt.ClickAt(2, 2)
	f.tt.Frame()
	if a.menus.open {
		t.Fatal("a press on the gutter left it open")
	}
}
