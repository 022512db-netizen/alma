package app

import (
	"bytes"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Every switch in the desktop app is one switch: settings, the composer's
// popovers, the herdr worktree dialog and chip, the workspace list. They
// were three sizes (32×19, 28×16 and a 0.75 scale) and the dense ones
// skipped the retro themes (user, 2026-12-11: 对齐样式).
func TestEverySwitchIsOneSize(t *testing.T) {
	for _, p := range []*theme.Palette{theme.Light(), theme.Dark()} {
		kinds := []struct {
			name string
			draw func(c *ui.Context, on bool)
		}{
			{"sSwitch", func(c *ui.Context, on bool) { sSwitch(c, p, "s", on) }},
			{"cmpSwitch", func(c *ui.Context, on bool) { cmpSwitch(c, p, "cmp", on, false) }},
			{"cmpWsSwitch", func(c *ui.Context, on bool) { cmpWsSwitch(c, p, "ws", on, false) }},
			{"hdsSmallSwitch", func(c *ui.Context, on bool) { hdsSmallSwitch(c, p, on) }},
			{"wsSmallSwitch", func(c *ui.Context, on bool) { wsSmallSwitch(c, p, "wss", on) }},
		}
		sizes := map[string]ui.Rect{}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Padding(16).Gap(12).Width(240).Background(p.Background).Children(func() {
				for _, k := range kinds {
					ui.Row(c.Key(k.name)).Gap(12).Children(func() {
						for _, on := range []bool{false, true} {
							box := ui.Row(c.Key(on)).Shrink(0)
							box.Children(func() { k.draw(c, on) })
							if on { // last frame's layout
								sizes[k.name] = box.Bounds()
							}
						}
					})
				}
			})
		}, 240, 220)
		tt.SetScale(2)
		for i := 0; i < 40; i++ {
			tt.Frame()
		}
		for _, k := range kinds {
			got := sizes[k.name]
			if got.W != mgSwitchW || got.H != mgSwitchH {
				t.Errorf("dark=%v: %s is %.2f×%.2f, not the switch's %d×%d", p.Dark, k.name, got.W, got.H, mgSwitchW, mgSwitchH)
			}
		}
		if dir := os.Getenv("ALMA_SWITCH_SHOTS"); dir != "" {
			var b bytes.Buffer
			_ = png.Encode(&b, tt.Image())
			name := "switches-light.png"
			if p.Dark {
				name = "switches-dark.png"
			}
			_ = os.WriteFile(dir+"/"+name, b.Bytes(), 0o644)
		}
	}
}
