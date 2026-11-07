package app

// Motion parity (d4): .shimmer-text.shimmer-text-active as index.css
// plays it now: a continuous 2s linear sweep (no longer a 25fps step,
// which made the band jump), every label on one shared phase. The text is
// foreground at 45% with a band half the label wide at 90% (transparent
// 0%, solid 40-60%, transparent 100%) moving background-position -100% to
// 250%, so its left edge runs from -50% to 125% of the label. CSS clips
// the gradient to the glyphs; here each rune takes the band's color at
// its center.

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const mpShimmerPeriod = 2 * time.Second

// mpShimmerPhase is the sweep's linear progress (0-1) at now, on the
// shared animation clock's origin so every label sweeps together.
func mpShimmerPhase(now time.Time) float32 {
	n := p3ClockSince(now)
	return float32(n%int64(mpShimmerPeriod)) / float32(mpShimmerPeriod)
}

// mpShimmerBand is the band's cover (0-1) at x, a fraction of the
// label's width, at phase t.
func mpShimmerBand(x, t float32) float32 {
	left := -.5 + 1.75*t
	u := (x - left) / .5
	switch {
	case u <= 0 || u >= 1:
		return 0
	case u < .4:
		return u / .4
	case u <= .6:
		return 1
	}
	return (1 - u) / .4
}

// mpShimmer recolors spans as the sweep paints them at this frame and
// asks for the next one. Runes whose color rounds the same share a span.
func mpShimmer(c *ui.Context, p *theme.Palette, spans []ui.Span) []ui.Span {
	return m1ShimmerSpans(c, p, spans) // m1_shimmer.go: the element carries the gradient (m1ShimmerOn)
}
