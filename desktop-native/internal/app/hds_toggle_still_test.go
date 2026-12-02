package app

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// sukkk: switching Alma, Herdr and Desktop made the tabs jump — the
// computer's row sat over them on two sides and not on Remote Desktop's.
// The tabs now come first and stay put on all three sides, in each
// sidebar mode.
func TestHdsToggleStaysPut(t *testing.T) {
	for _, mode := range []string{"project", "simple", "gtd"} {
		a, _ := liveApp()
		a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
		a.sidebarMode = mode
		tt := ui.NewTester(a.View, 1200, 760)
		tt.Advance(600 * time.Millisecond)
		tt.Frame()
		var first float32
		for i, route := range []string{"", a.hdsSidePath(true), a.hdsScreenPath()} {
			if route != "" {
				a.navigate(route)
			}
			tt.Advance(800 * time.Millisecond)
			tt.Frame()
			y, ok := float32(0), false
			for _, r := range tt.FindAll("Herdr") {
				if r.X < 400 && (!ok || r.Y < y) {
					y, ok = r.Y, true
				}
			}
			if !ok {
				t.Fatalf("%s side %d: no Herdr tab", mode, i)
			}
			if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
				if f, err := os.Create(dir + "/hds-still-" + mode + "-" + string(rune('0'+i)) + ".png"); err == nil {
					_ = png.Encode(f, tt.Image())
					f.Close()
				}
			}
			if i == 0 {
				first = y
			} else if y != first {
				t.Errorf("%s side %d: the tabs at y=%v, on the Alma side at %v", mode, i, y, first)
			}
		}
	}
}
