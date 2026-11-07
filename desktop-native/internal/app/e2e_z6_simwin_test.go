//go:build e2e

package app

// The popped-out simulator window (RemoteSimulator.tsx SimulatorWindow):
// the frame comes up with the pointer on the title strip, holds the
// title, " · host" at 55%, the gap-0.5 button group and, pinned, a white
// filled pin; it fades out 700ms after the pointer leaves the rim.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2EZ6SimWindow(t *testing.T) {
	f := hdtLoadFixtures(t)
	srv := hdtFakeHost(t, f)
	b := &herdr.Backend{HostID: "mini", Base: srv.URL}
	var sw *hdtSimWin
	a, p, tt := hdtE2E(t, 300, 600, func(a *App, c *ui.Context, pal *theme.Palette) {
		if sw == nil {
			sw = &hdtSimWin{st: a.hdtSimFor(b, "SIM1", true), hostID: "mini", hostName: "Studio Mac", name: "iPhone 17 Pro"}
		}
		ui.Box(c).Grow(1).FillHeight().Background(ui.RGB(120, 140, 170)).Children(func() { a.hdtSimWindowView(c, sw) })
	})
	p.until(t, "the simulator still", 10*time.Second, tt, func() bool { return sw != nil && sw.st.img != nil })
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		tt.Move(150, 300)
		hdtSettle(p, tt, 1200*time.Millisecond)
		if sw.frameOn {
			t.Errorf("%s: the frame is up with the pointer mid-screen", scheme)
		}
		shot(t, tt, "z6-simwin-bare-"+scheme)
		tt.Move(150, 20)
		hdtSettle(p, tt, 400*time.Millisecond)
		if !sw.frameOn || !tt.HasText("iPhone 17 Pro · Studio Mac") {
			t.Errorf("%s: frame %v texts %q", scheme, sw.frameOn, tt.Texts())
		}
		shot(t, tt, "z6-simwin-frame-"+scheme)
		if err := tt.Click("Keep on top"); err != nil {
			t.Fatal(err)
		}
		tt.Move(150, 20)
		hdtSettle(p, tt, 400*time.Millisecond)
		if !sw.onTop {
			t.Errorf("%s: pin did not pin", scheme)
		}
		shot(t, tt, "z6-simwin-pinned-"+scheme)
		_ = tt.Click("Keep on top")
		// The rim (8px) still holds the frame; mid-screen lets it go.
		tt.Move(4, 300)
		hdtSettle(p, tt, 1000*time.Millisecond)
		if !sw.frameOn {
			t.Errorf("%s: the frame dropped on the rim", scheme)
		}
		tt.Move(40, 300)
		hdtSettle(p, tt, 1000*time.Millisecond)
		if sw.frameOn {
			t.Errorf("%s: the frame stayed 28px inside the side", scheme)
		}
	}
}
