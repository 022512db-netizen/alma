package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// over is c composited on an opaque surface, as one channel sum.
func fb1Over(c, surface ui.Color) float32 {
	a := float32(c.A) / 255
	mix := func(f, b uint8) float32 { return float32(f)*a + float32(b)*(1-a) }
	return mix(c.R, surface.R) + mix(c.G, surface.G) + mix(c.B, surface.B)
}

func fb1Sum(c ui.Color) float32 { return float32(c.R) + float32(c.G) + float32(c.B) }

// Inline code shows as code — a visible wash behind it — in a reply and in
// your own bubble, light and dark (Discord: humorce: "the inline code in
// the Mac, whether it is user or agent, has no style").
func TestFb1InlineCodeHasAWash(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := theme.For(dark)
		reply := markdown.Theme{FontSize: msgProseSize}
		msgProseTheme(&reply, p)
		user := markdown.Theme{FontSize: textBody}
		fb1UserMd(&user, p.ChatUserFg)
		for _, c := range []struct {
			name     string
			bg       ui.Color
			surfaces ui.Color
		}{{"reply", reply.CodeBackground, p.Background}, {"bubble", user.CodeBackground, p.ChatUserBg}, {"grey bubble", user.CodeBackground, p.Muted}} {
			d := fb1Over(c.bg, c.surfaces) - fb1Sum(c.surfaces)
			if d < 0 {
				d = -d
			}
			if d < 3*12 { // under ~12/255 a channel the wash does not read
				t.Errorf("dark=%v %s: code wash %v on %v differs by %.0f/765", dark, c.name, c.bg, c.surfaces, d)
			}
		}
	}
}
