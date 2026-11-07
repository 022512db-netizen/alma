package app

import (
	"github.com/egoist/mygo/ui"
)

// wxLonghornSkin is a Longhorn theme's .win98-window-controls button
// (longhorn.css, longhorn-dark.css): a 3px-rounded vertical gradient tile
// with a 1px outline, a 1px inset top highlight, an inset glow on hover
// and a flat darker gradient while pressed; the glyphs take the theme's
// colour, the close included.
type wxLonghornSkin struct {
	stops      []ui.GradientStop // base: 180deg, 0 / 60% / 100%
	downFrom   ui.Color          // :active gradient
	downTo     ui.Color
	border     ui.Color
	topInset   ui.Color // inset 0 1px
	hoverGlow  ui.Color // inset 0 0 3px 2px
	glyphColor ui.Color
}

var wxLonghornSkins = map[string]wxLonghornSkin{
	"longhorn": {
		stops:    []ui.GradientStop{{Color: ui.Hex("#ffffff"), At: 0}, {Color: ui.Hex("#e7eefb"), At: 0.6}, {Color: ui.Hex("#d8e4f8"), At: 1}},
		downFrom: ui.Hex("#d5e0f2"), downTo: ui.Hex("#e4ecf9"),
		border: ui.Hex("#7e9cc9"), topInset: ui.Hex("#ffffff"), hoverGlow: ui.Hex("#d0e2ff"),
		glyphColor: ui.Hex("#3b6db8"),
	},
	"longhorn-dark": {
		stops:    []ui.GradientStop{{Color: ui.Hex("#30303a"), At: 0}, {Color: ui.Hex("#1c1c22"), At: 0.6}, {Color: ui.Hex("#141419"), At: 1}},
		downFrom: ui.Hex("#121217"), downTo: ui.Hex("#1e1e25"),
		border: ui.Hex("#4a4a56"), topInset: ui.Hex("#3c3c46"), hoverGlow: ui.RGBA(133, 120, 199, 0.45),
		glyphColor: ui.Hex("#d5d5de"),
	},
}

// wxLonghornButton skins b for theme name and returns the glyph colour; ok
// is false for the other retro themes, which keep the Win98 bevel. While
// the window is blurred ([data-win98-blurred]) the tile takes
// filter: saturate(0.5) opacity(0.75); the glyph colour comes back
// already desaturated.
func wxLonghornButton(b ui.Element, name string, hovered, down, blurred bool) (glyph ui.Color, ok bool) {
	s, ok := wxLonghornSkins[name]
	if !ok {
		return ui.Color{}, false
	}
	// :hover and :active set filter: none.
	blurred = blurred && !hovered && !down
	sat := func(c ui.Color) ui.Color {
		if blurred {
			return wxSaturate(c, 0.5)
		}
		return c
	}
	b.ForceRadius(3).Border(1, sat(s.border)) // z6: rounds under SquareCorners
	if down {
		b.LinearGradient(ui.LinearGradient{From: sat(s.downFrom), To: sat(s.downTo), Angle: 180})
	} else {
		stops := s.stops
		if blurred {
			stops = make([]ui.GradientStop, len(s.stops))
			for i, st := range s.stops {
				stops[i] = ui.GradientStop{Color: sat(st.Color), At: st.At}
			}
		}
		b.LinearGradient(ui.LinearGradient{Angle: 180, Stops: stops})
		b.InsetShadow(0, 1, 0, 0, sat(s.topInset))
		if hovered {
			b.InsetShadow(0, 0, 3, 2, sat(s.hoverGlow))
		}
	}
	if blurred {
		b.Opacity(0.75)
	}
	return sat(s.glyphColor), true
}

// wxSaturate is CSS filter saturate(amount) on c (the Filter Effects
// matrix, in sRGB).
func wxSaturate(c ui.Color, s float32) ui.Color {
	r, g, b := float32(c.R), float32(c.G), float32(c.B)
	cl := func(v float32) uint8 { return uint8(min(255, max(0, v+0.5))) }
	nr := (0.213+0.787*s)*r + (0.715-0.715*s)*g + (0.072-0.072*s)*b
	ng := (0.213-0.213*s)*r + (0.715+0.285*s)*g + (0.072-0.072*s)*b
	nb := (0.213-0.213*s)*r + (0.715-0.715*s)*g + (0.072+0.928*s)*b
	return ui.RGBA(cl(nr), cl(ng), cl(nb), float32(c.A)/255)
}
