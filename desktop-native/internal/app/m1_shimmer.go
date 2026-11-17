package app

// Motion parity (m1): .shimmer-text.shimmer-text-active as index.css paints
// it, a gradient and not a per-rune color. The element's background is
// foreground at 45% under linear-gradient(90deg, transparent, fg 90% 40%,
// fg 90% 60%, transparent) sized 50% of the padding box, its position
// swept -100% to 250% over 2s linear (the band's left edge from -50% to
// 125% of the box), clipped to the glyphs. Over the base the band
// composites to alpha .45 + .9·f·(1 - .45) = .45 + .495·f, f the band's
// cover at x. Here the text draws in opaque foreground and a ColorEffect
// scales each pixel by that alpha, so the band's edge falls through a
// glyph as Chrome's does. Behind another app or under reduced motion the
// animation is none: the text rests at foreground 45%.

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const m1ShimmerSrc = `package main

var T float
var W float

func ColorEffect(pos vec2, color vec4) vec4 {
	w := rectSize().x
	if W > 0 {
		if W < w {
			w = W
		}
	}
	u := (pos.x/w - (-0.5 + 1.75*T)) / 0.5
	f := 0.0
	if u > 0 && u < 1 {
		if u < 0.4 {
			f = u / 0.4
		} else if u <= 0.6 {
			f = 1
		} else {
			f = (1 - u) / 0.4
		}
	}
	return color * (0.45 + 0.495*f)
}
`

var m1Shim = sync.OnceValues(func() (*shader.Shader, *shader.Values) {
	s := shader.MustCompile(m1ShimmerSrc)
	return s, s.NewValues()
})

var m1ShimT = sync.OnceValue(func() shader.Uniform {
	s, _ := m1Shim()
	return s.Uniform("T")
})

// m1ShimmerSpans recolors spans for a shimmer label: opaque foreground
// while the sweep runs (m1ShimmerOn scales it), foreground at 45% while it
// rests. CSS makes every inner span's color transparent, so the muted
// "rest" of a phase label shimmers like its verb.
func m1ShimmerSpans(c *ui.Context, p *theme.Palette, spans []ui.Span) []ui.Span {
	col := p.Foreground.Alpha(.45)
	if m1ShimmerRuns(c) {
		col = p.Foreground
	}
	out := make([]ui.Span, len(spans))
	for i, s := range spans {
		s.Color = col
		out[i] = s
	}
	return out
}

// m1ShimmerRuns reports whether the sweep plays: the window focused and
// motion not reduced.
func m1ShimmerRuns(c *ui.Context) bool {
	return d1Active(c) && !c.Preferences().ReduceMotion
}

// m1ShimmerOn sweeps the band over e, whose box is the CSS element's
// padding box, at this frame on the shared phase, and asks for the next.
func m1ShimmerOn(c *ui.Context, e ui.Element) ui.Element {
	t, ok := d1ShimmerPhase(c)
	if !ok {
		return e
	}
	s, v := m1Shim()
	v.Float(m1ShimT(), t)
	return e.Effect(s.Effect(shader.Options{Values: v}))
}

// m1ShimmerOnText is m1ShimmerOn over the first w points of e, where its
// glyphs are: a title that grows to fill its row (the sidebar's) sweeps
// its text, as T3Code's overlay spans only the title, and not the empty
// row after it, where most of the 2s would pass with nothing lit.
func m1ShimmerOnText(c *ui.Context, e ui.Element, w float32) ui.Element {
	t, ok := d1ShimmerPhase(c)
	if !ok {
		return e
	}
	s, _ := m1Shim()
	return e.Effect(s.Effect(shader.Options{Uniforms: map[string]any{"T": t, "W": w}}))
}
