//go:build e2e

package app

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EPmwPopup is the macOS more menu in its own window, against the
// server: the main window places and shows the popup (a fake host whose
// Tester draws the popup's content at the size placed), the popup is sized
// to the bubble with the prompt apps loaded, and its shots (fade in, open,
// item hover, fade out), light and dark, match the in-window bubble's
// (TestE2EPal's m*-shots) inside the 16/16/13 shadow gutter. An item run
// from the popup closes it and redraws the main window.
func TestE2EPmwPopup(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	f := &pmwFake{}
	a.menus.pmw.host = f
	main := ui.NewTester(a.View, 1280, 820)
	main.SetScale(2)
	f.tt = ui.NewTester(a.pmwView, 280, 440)
	f.tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, main, func() bool { return a.connected && a.threadsReady })
	cx, cy := float32(15.625+22.75/2), float32(781.625+22.75/2)
	main.Move(cx, cy)
	p.until(t, "prompt apps", 10*time.Second, main, func() bool { return a.menus.appsLoaded })
	if !a.menus.open || f.shows != 1 {
		t.Fatalf("hover: open %v, shows %d", a.menus.open, f.shows)
	}
	f.tt.Frame()
	pmwAdvance(main, f, time.Second)
	for _, s := range []string{"Gallery", "Settings", "Manage Prompt Apps"} {
		if !f.tt.HasText(s) {
			t.Fatalf("popup lacks %q: %v", s, f.tt.Texts())
		}
	}
	if main.HasText("Gallery") {
		t.Fatal("the main window drew the menu too")
	}
	r := f.places[len(f.places)-1]
	// On the button's top, wherever the footer puts it (it sat at 782).
	if top := int(math.Round(float64(a.menus.pmw.trig.Y))); r.Y+r.Height != top || r.Height <= pmwPadTop+pmwPadBottom || r.Width != int(a.menus.w+0.99)+2*pmwPadX {
		t.Fatalf("window %+v for bubble %vx%v", r, a.menus.w, a.menus.pmw.bubH)
	}
	// Close it, then shoot it opening, open, hovered and closing.
	main.Move(700, 400)
	main.Frame()
	pmwAdvance(main, f, time.Second)
	if a.menus.open || f.hides != 1 {
		t.Fatalf("hover out: open %v, hides %d", a.menus.open, f.hides)
	}
	for _, scheme := range []string{"light", "dark"} {
		main.SetDark(scheme == "dark")
		f.tt.SetDark(scheme == "dark")
		sh := func(name string) { shot(t, f.tt, "pmw-"+scheme+"-"+name) }
		main.Move(cx, cy)
		main.Frame()
		f.tt.Frame()
		pmwAdvance(main, f, 50*time.Millisecond)
		sh("in-50")
		pmwAdvance(main, f, 50*time.Millisecond)
		sh("in-100")
		pmwAdvance(main, f, 600*time.Millisecond)
		sh("open")
		shot(t, main, "pmw-"+scheme+"-main")
		g, ok := f.tt.Find("Gallery")
		if !ok {
			t.Fatal("no Gallery item")
		}
		main.Move(700, 400) // to the popup, as the pointer leaves the button
		main.Frame()
		f.tt.Move(g.X+g.W/2, g.Y+g.H/2)
		pmwAdvance(main, f, 400*time.Millisecond)
		if !a.menus.open {
			t.Fatal("closed with the pointer on the popup")
		}
		sh("item-hover")
		f.tt.Move(1, 1)
		f.tt.Frame()
		pmwAdvance(main, f, pmCloseDelay)
		pmwAdvance(main, f, 50*time.Millisecond)
		sh("out-50")
		pmwAdvance(main, f, time.Second)
		if a.menus.open {
			t.Fatal("still open after leaving the popup")
		}
	}

	// An item closes it; the main window hears it.
	main.Move(cx, cy)
	main.Frame()
	f.tt.Frame()
	pmwAdvance(main, f, time.Second)
	ext := a.showExternal
	label := "Show External Chats"
	if a.menus.external {
		label = "Hide External Chats"
	}
	if err := f.tt.Click(label); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	p.until(t, "the main window's redraw", 5*time.Second, main, func() bool { return !a.menus.pmw.was })
	if a.menus.open || a.showExternal == ext {
		t.Fatalf("item: open %v, external %v", a.menus.open, a.showExternal)
	}
}
