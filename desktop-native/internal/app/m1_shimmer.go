package app

// Motion parity (m1): .shimmer-text.shimmer-text-active as index.css paints
// it, a gradient and not a per-rune color. The element's background is
// foreground at 45% under linear-gradient(90deg, transparent, fg 90% 40%,
// fg 90% 60%, transparent) sized 50% of the padding box, its position
// swept -100% to 250% over 2s linear (the band's left edge from -50% to
// 125% of the box), clipped to the glyphs. Over the base the band
// composites to alpha .45 + .9·f·(1 - .45) = .45 + .495·f, f the band's
// cover at x. Here the text takes that gradient as it paints
// (ui PaintTextGradient), so the band's edge falls through a glyph as
// Chrome's does. It was a shader over the element's bitmap, which put a
// layer in every frame of the sweep and changed the element's whole box,
// a row 1365 px wide for a word of 60 (postmortem 429). Behind another app
// or under reduced motion the animation is none: the text rests at
// foreground 45%.

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// m1ShimmerSpans recolors spans for a shimmer label: opaque foreground
// while the sweep runs (m1ShimmerOn paints it), foreground at 45% while it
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

// m1ShimmerOn sweeps the band over the text of e, whose box is the CSS
// element's padding box, on the shared phase, the band moving as the
// frames paint.
func m1ShimmerOn(c *ui.Context, p *theme.Palette, e ui.Element) ui.Element {
	return m1ShimmerOnText(c, p, e, 0)
}

// m1ShimmerOnText is m1ShimmerOn over the first w points of e (0: all),
// where its glyphs are: a title that grows to fill its row (the sidebar's)
// sweeps its text, as T3Code's overlay spans only the title, and not the
// empty row after it, where most of the 2s would pass with nothing lit.
//
// Each paint asks for the next at the endless animations' rate, on the
// display's refreshes (AnimationFrameRate) as the working dots do, so what
// moves in a window moves in the same frames: on a timer of its own
// (Painter.After) the sweep's 30 a second and the shared clock's 25 fell
// between each other, some 55 frames a second.
func m1ShimmerOnText(c *ui.Context, p *theme.Palette, e ui.Element, w float32) ui.Element {
	if !m1ShimmerRuns(c) {
		return e
	}
	fg, stops := p.Foreground, make([]ui.GradientStop, 0, 6)
	return e.PaintTextGradient(func(pt *ui.Painter, box ui.Rect) ui.LinearGradient {
		pt.AnimationFrameRate(d1LoopFPS)
		over := float32(1)
		if w > 0 && w < box.W {
			over = w / box.W
		}
		stops = m1ShimmerStops(stops[:0], fg, d1ShimmerAt(pt.Now()), over)
		return ui.LinearGradient{Angle: 90, Stops: stops}
	})
}

// m1ShimmerStops appends the sweep's gradient at phase t to stops, across
// a box of which the text takes the first over (0–1]: the band's corners
// that are in the box, between its two edges. With the band outside, the
// edges alone, the same at every t: such a frame changes nothing.
func m1ShimmerStops(stops []ui.GradientStop, fg ui.Color, t, over float32) []ui.GradientStop {
	at := func(x float32) ui.GradientStop {
		return ui.GradientStop{Color: fg.Alpha(.45 + .495*mpShimmerBand(x, t)), At: x * over}
	}
	left, right := -.5+1.75*t, 1/over
	stops = append(stops, at(0))
	for _, u := range [...]float32{0, .4, .6, 1} {
		if x := left + .5*u; x > 0 && x < right {
			stops = append(stops, at(x))
		}
	}
	return append(stops, at(right))
}
