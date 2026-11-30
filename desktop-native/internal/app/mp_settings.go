package app

// Motion parity (d4) in the Settings window: Radix Select's content
// closes at once (SelectContent has no Presence, so its animate-out never
// plays), and shadcn's Input / Textarea run transition-[color,box-shadow]:
// focus snaps the border to ring color and fades the 3px ring in over
// 150ms.

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mpSelectShown is presence.shown for a Radix Select: no exit.
func mpSelectShown(s *presence, open bool) bool {
	if !open {
		*s = presence{}
	}
	return s.shown(open)
}

type mpRingKey struct{}

// mpRing draws a text control's focus ring, ring-[3px] ring-ring/50 inset
// inside the border, fading over 150ms along Tailwind's default curve.
func mpRing(e ui.Element, p *theme.Palette, focused bool) {
	v := float32(0)
	if focused {
		v = 1
	}
	if v = fadeValue(e, mpRingKey{}, v, hoverDuration); v > 0 {
		e.FloatShadow(0, 0, 0, 3, p.Ring.Alpha(0.22*v)) // Magpie: 0 0 0 3px accent 22%
	}
}
