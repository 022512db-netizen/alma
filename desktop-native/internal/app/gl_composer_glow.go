package app

// While the model answers, an arc of the accent runs round the composer's
// edge (as FlowDown's input does): the place the next message goes says,
// without a word, that the reply is still coming. Constant motion, so
// linear, a turn every 3 s; under reduced motion the edge holds a still
// accent tint instead.

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const glComposerTurn = 3 * time.Second

// glComposerStops is the edge's ring: the plain border, swelling into the
// accent over a fifth of the way round and back.
func glComposerStops(p *theme.Palette) []ui.GradientStop {
	b, acc := p.Border, p.Primary
	return []ui.GradientStop{
		{Color: b, At: 0},
		{Color: b, At: .6},
		{Color: acc.Alpha(.45), At: .72},
		{Color: acc, At: .8},
		{Color: acc.Alpha(.45), At: .88},
		{Color: b, At: 1},
	}
}

// glComposerEdge dresses form, whose corners are radius, while streaming.
func glComposerEdge(c *ui.Context, form ui.Element, p *theme.Palette, radius float32, streaming bool) {
	// A retro look (POI, Win98, XP) has no card round the field
	// (w3Composer): the arc drew a rounded frame of its own round the
	// square field, lit a stretch of its top or bottom, and missed the
	// left (Discord: pseudoyu). The Stop button says a reply is coming.
	if !streaming || w3On() {
		return
	}
	if c.Preferences().ReduceMotion {
		form.Border(1, p.Primary.Alpha(.5))
		return
	}
	// The plain border gives way to the ring, which keeps its place.
	form.Border(1, ui.Color{}).DrawOver(glEdgePainter(c, p, radius))
}

// glEdgeOverlay is the same arc for a field whose edge is a shadow ring
// (the herdr composer): an overlay of the field's shape, out of the
// layout, so the arc costs the content no room. Build it as the field's
// first child.
func glEdgeOverlay(c *ui.Context, p *theme.Palette, radius float32, on bool) {
	if !on {
		return
	}
	o := ui.Box(c.Key("gl-edge")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(radius).PassThrough()
	if c.Preferences().ReduceMotion {
		o.Border(1, p.Primary.Alpha(.5))
		return
	}
	o.DrawOver(glEdgePainter(c, p, radius))
}

// The arc's frames a second: an even share of the display's refreshes
// (60 of 60 or 120 Hz, 72 of 144 Hz), 20 behind another app.
const (
	glEdgeFPS           = 60
	glEdgeFPSBackground = 20
)

// glEdgePainter strokes the ring at the angle of the frame being painted
// and asks for the next. The arc turns at paint time, so its frames paint
// this callback alone, on the display's refreshes: as a Loop on the
// border it rebuilt the whole window on a 30 fps timer of its own, out
// of step with the refreshes (a 144 Hz display showed a step for 4 and 5
// of them in turn, and a late build dropped one), and stepped 12 degrees
// a frame, tens of points where the arc runs along a wide composer's
// long edge (Omarchy: "the composer's flowing light stutters").
func glEdgePainter(c *ui.Context, p *theme.Palette, radius float32) func(*ui.Painter, ui.Rect) {
	stops := glComposerStops(p)
	fps := float32(glEdgeFPS)
	if !c.WindowFocused() {
		fps = glEdgeFPSBackground
	}
	return func(pt *ui.Painter, r ui.Rect) {
		turn := float32(pt.Now().UnixNano()%int64(glComposerTurn)) / float32(glComposerTurn)
		pt.StrokeConicGradient(r, ui.ConicGradient{Stops: stops, Angle: turn * 360}, radius, 1)
		pt.AnimationFrameRate(fps)
	}
}
