package theme

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// r3Selection is index.css's ::selection: the primary color in oklch with
// lightness +0.08, chroma ×0.82 at alpha 0.48 (.dark: +0.06, ×0.88, 0.42).
//
// Not the picked row's --sel (p.Sel): that wash is a step off the window,
// the same as a user bubble's Muted in dark, so text selected in a bubble
// did not show (Discord: Aliboit).
func r3Selection(p *Palette) ui.Color {
	l, c, h := r3Oklch(p.Primary)
	if c < 0.06 { // an ink, white or slate primary: a quiet mist-blue wash
		if p.Dark {
			return ui.Oklch(0.5, 0.045, 250).Alpha(0.5)
		}
		return ui.Oklch(0.88, 0.035, 250).Alpha(0.7)
	}
	if p.Dark {
		return ui.Oklch(l+0.06, c*0.88, h).Alpha(0.42)
	}
	return ui.Oklch(l+0.08, c*0.82, h).Alpha(0.48)
}

// r3Oklch converts an sRGB color to oklch (lightness, chroma, hue degrees).
func r3Oklch(col ui.Color) (l, c, h float32) {
	lin := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	r, g, b := lin(col.R), lin(col.G), lin(col.B)
	lm := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	mm := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	sm := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	L := 0.2104542553*lm + 0.7936177850*mm - 0.0040720468*sm
	A := 1.9779984951*lm - 2.4285922050*mm + 0.4505937099*sm
	B := 0.0259040371*lm + 0.7827717662*mm - 0.8086757660*sm
	hd := math.Atan2(B, A) * 180 / math.Pi
	if hd < 0 {
		hd += 360
	}
	return float32(L), float32(math.Hypot(A, B)), float32(hd)
}
