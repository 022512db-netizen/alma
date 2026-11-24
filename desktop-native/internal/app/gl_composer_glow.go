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

type glComposerKey struct{}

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

// glComposerEdge dresses form while streaming.
func glComposerEdge(c *ui.Context, form ui.Element, p *theme.Palette, streaming bool) {
	if !streaming {
		return
	}
	if c.Preferences().ReduceMotion {
		form.Border(1, p.Primary.Alpha(.5))
		return
	}
	turn := form.Loop(glComposerKey{}, glComposerTurn, ui.Linear)
	form.Border(1, ui.Color{}).BorderConicGradient(ui.ConicGradient{Stops: glComposerStops(p), Angle: turn * 360})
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
	turn := o.Loop(glComposerKey{}, glComposerTurn, ui.Linear)
	o.Border(1, ui.Color{}).BorderConicGradient(ui.ConicGradient{Stops: glComposerStops(p), Angle: turn * 360})
}
