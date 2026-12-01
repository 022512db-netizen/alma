package app

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// artTermMinContrast is the terminal's minimumContrastRatio: a cell's text
// is nudged lighter or darker until it reads against its background, so a
// theme's white on a light background, black on a dark one, or the default
// text on an ANSI background never vanish. 3:1, not VS Code's 4.5: a
// scheme's own red or yellow keeps its hue, as the chat's code shows it.
const artTermMinContrast = 3.0

func termLum(c ui.Color) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func termRatio(a, b ui.Color) float64 {
	l1, l2 := termLum(a), termLum(b)
	return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)
}

// termContrast is fg moved away from bg (lighter on a dark bg, darker on a
// light one) in 10% steps until it reaches ratio; when that way runs out
// first, the other way, and the better of the two.
func termContrast(fg, bg ui.Color, ratio float64) ui.Color {
	if termRatio(fg, bg) >= ratio {
		return fg
	}
	clamp := func(v float64) uint8 { return uint8(math.Round(max(0, min(255, v)))) }
	step := func(c ui.Color, lighter bool) ui.Color {
		r, g, b := float64(c.R), float64(c.G), float64(c.B)
		if lighter {
			return ui.RGBA(clamp(r+(255-r)*0.1), clamp(g+(255-g)*0.1), clamp(b+(255-b)*0.1), 1)
		}
		return ui.RGBA(clamp(r*0.9), clamp(g*0.9), clamp(b*0.9), 1)
	}
	walk := func(lighter bool) ui.Color {
		c := fg
		for i := 0; i < 40 && termRatio(c, bg) < ratio; i++ {
			c = step(c, lighter)
		}
		return c
	}
	away := termLum(bg) < termLum(fg) || termLum(bg) < 0.18
	c := walk(away)
	if termRatio(c, bg) >= ratio {
		return c
	}
	if o := walk(!away); termRatio(o, bg) > termRatio(c, bg) {
		return o
	}
	return c
}

// readable is fg as drawn on bg, memoized per theme.
func (t *artTermTheme) readable(fg, bg ui.Color) ui.Color {
	k := [2]ui.Color{fg, bg}
	if c, ok := t.contrast[k]; ok {
		return c
	}
	if t.contrast == nil {
		t.contrast = map[[2]ui.Color]ui.Color{}
	}
	c := termContrast(fg, bg, artTermMinContrast)
	t.contrast[k] = c
	return c
}
