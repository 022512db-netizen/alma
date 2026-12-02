//go:build e2e

package app

// The simulator picker, long enough to scroll. A running device's Shut
// Down sits clear of the scroll bar's track: with macOS's overlay bars the
// pointer on the track brings the bar up, and an 8-DIP bar's 14-DIP track
// took the button's right half, so the bar covered the button the moment
// the pointer reached it. The bar is the 4-DIP thumb Electron's 8px scroll
// bar with a 2px clear border showed.

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2EHdtSimPickerScrollbar(t *testing.T) {
	oldBars := ui.ScrollbarsOnScroll
	ui.ScrollbarsOnScroll = true
	defer func() { ui.ScrollbarsOnScroll = oldBars }()
	b := &herdr.Backend{HostID: "mini", Base: "http://127.0.0.1:1"}
	var devs []herdr.SimulatorDevice
	for i, n := range []string{"iPhone 17 Pro", "send-jump", "Hunch Demo", "iPhone 16e", "iPhone 17", "iPhone 17 Pro Max", "iPhone Air", "Phone fullstays", "shot-glass"} {
		st := "Shutdown"
		if i < 2 {
			st = "Booted"
		}
		devs = append(devs, herdr.SimulatorDevice{UDID: fmt.Sprintf("P%d", i), Name: n, Family: "iPhone", Runtime: "iOS 26.3", State: st})
	}
	for i, n := range []string{"iPad (A16)", "iPad Air 11-inch (M3)", "iPad Air 13-inch (M3)", "iPad mini (A17 Pro)", "iPad Pro 11-inch (M5)", "iPad Pro 13-inch (M5)"} {
		devs = append(devs, herdr.SimulatorDevice{UDID: fmt.Sprintf("D%d", i), Name: n, Family: "iPad", Runtime: "iOS 26.3", State: "Shutdown"})
	}
	open := true
	var pres presence
	pk := hdtPicker{host: "mini", devices: devs}
	a, p, tt := hdtE2E(t, 300, 520, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Fill().Padding(8, 30, 0, 0).AlignItems(ui.End).Children(func() {
			trig := hdtGhost(c, hdtIconSmartphone, 26, 13, radiusMd, pal.MutedForeground, pal.Foreground, pal.Muted, "Pick", false)
			a.hdtSimPicker(c, pal, b, trig, &open, &pres, &pk, "", true, func(herdr.SimulatorDevice) {})
		})
	})
	at := func(x, y float32) [4]uint8 {
		c := tt.Image().RGBAAt(int(x*2), int(y*2))
		return [4]uint8{c.R, c.G, c.B, c.A}
	}
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		tt.Move(10, 500)
		hdtSettle(p, tt, 1600*time.Millisecond) // any bar from before has faded
		var offs []ui.Rect
		for _, r := range tt.FindAll("Shut Down") {
			if r.W == r.H && r.W > 0 { // the buttons, not a tip
				offs = append(offs, r)
			}
		}
		trig, ok := tt.Find("Pick")
		if len(offs) != 2 || !ok {
			t.Fatalf("%s: Shut Down %v, trigger %v", scheme, offs, ok)
		}
		off := offs[0]
		// Inside the panel's 1-DIP border the track is the 4-DIP thumb
		// and 6 more; the thumb is 3 in from the edge.
		edge := trig.X + trig.W - 1
		if right := off.X + off.W; right > edge-10 {
			t.Errorf("%s: Shut Down ends at %.2f, on the track from %.2f", scheme, right, edge-10)
		}
		y := off.Y + off.H/2
		lane := func() [4]uint8 { return at(edge-5, y) }
		beside := func() [4]uint8 { return at(edge-9, y) }
		// The pointer on the button leaves the bar down.
		tt.Move(off.X+off.W/2, y)
		hdtSettle(p, tt, 300*time.Millisecond)
		shot(t, tt, "hdt-simpicker-hover-"+scheme)
		if lane() != beside() {
			t.Errorf("%s: the bar is up with the pointer on Shut Down", scheme)
		}
		// A scroll brings it up, in its lane beside the button.
		tt.Wheel(off.X, y, 0, 40)
		hdtSettle(p, tt, 150*time.Millisecond)
		tt.Wheel(off.X, y, 0, -200)
		hdtSettle(p, tt, 250*time.Millisecond)
		tt.Move(off.X+off.W/2, y)
		hdtSettle(p, tt, 100*time.Millisecond)
		shot(t, tt, "hdt-simpicker-scrolled-"+scheme)
		if lane() == beside() {
			t.Errorf("%s: no thumb in the lane after a scroll", scheme)
		}
	}
}
