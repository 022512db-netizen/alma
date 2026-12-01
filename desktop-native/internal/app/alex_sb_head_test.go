package app

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// Discord (Alex): one new-chat button, the window's, on either side — on
// Herdr it is New tab, and the header's own pen is gone — and the
// computer above the Alma/Herdr toggle, the outer choice over the inner.
func TestAlexSidebarHead(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, _ := liveApp()
		a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
		tt := ui.NewTester(a.View, 1200, 760)
		tt.SetDark(dark)
		settle := func() {
			for range 4 {
				tt.Advance(200 * time.Millisecond)
				tt.Frame()
			}
		}
		settle()
		scheme := map[bool]string{false: "light", true: "dark"}[dark]
		check := func(side, seg, pen string) {
			t.Helper()
			host, ok := tt.Find(hdsHostName(nil))
			if !ok {
				t.Fatalf("%s %s: no computer picker; texts %q", scheme, side, tt.Texts())
			}
			sw, ok := tt.Find(seg)
			if !ok {
				t.Fatalf("%s %s: no %s segment", scheme, side, seg)
			}
			if host.Y+host.H > sw.Y+1 {
				t.Fatalf("%s %s: the computer (y %v) is not above the toggle (y %v)", scheme, side, host.Y, sw.Y)
			}
			if n := len(tt.FindAll(pen)); n != 1 {
				t.Fatalf("%s %s: %d %q buttons, want 1", scheme, side, n, pen)
			}
			if dir := os.Getenv("ALMA_ALEX_SHOTS"); dir != "" {
				if f, err := os.Create(dir + "/alex-" + scheme + "-" + side + ".png"); err == nil {
					_ = png.Encode(f, tt.Image())
					f.Close()
				}
			}
		}
		check("alma", "Alma", "New Chat")
		a.navigate("/agents")
		settle()
		if !herdr.IsAgentsPath(a.cvRoute()) {
			t.Fatalf("not on the Herdr side: %q", a.cvRoute())
		}
		check("herdr", "Herdr", "New tab")
		if _, ok := tt.Find("New Chat"); ok {
			t.Fatalf("%s herdr: the window's button still says New Chat", scheme)
		}
	}
}
