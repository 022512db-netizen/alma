package app

// Motion parity (d4): small enter fixes for hand-rolled tooltips and loops.

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mpCSSEaseInOut is CSS's `ease-in-out` keyword (not Tailwind's ease-in-out).
var mpCSSEaseInOut = ui.CubicBezier(.42, 0, .58, 1)

// mpTipShown remembers, per tip, the last frame it drew.
var mpTipShown = map[string]time.Time{}

// mpTipEnter rewinds tip's enter animation (key) to 0 when the tip was not
// on screen a moment ago, so its first AnimateWith plays from the start
// instead of returning the target at once. Call it first in the tip body.
func mpTipEnter(c *ui.Context, tip ui.Element, key any, id string) {
	now := c.Now()
	if last, ok := mpTipShown[id]; !ok || now.Sub(last) > 100*time.Millisecond {
		tip.Jump(key, 0)
	}
	mpTipShown[id] = now
}

// mpToastScale keys a sonner toast's stacked scale (1 - .05·index), which
// sonner moves with the rest of its transform over 400ms ease.
type mpToastScale struct{}

type mpCloseOpKey struct{}
type mpCloseBgKey struct{}

// mpToastCloseHover is sonner's [data-close-button] transition (opacity
// 100ms, background 200ms, ease): the close glyph's .5 → 1 and the hover
// surface fade instead of snapping. It paints b's background and returns
// the glyph's opacity.
func mpToastCloseHover(b ui.Element, p *theme.Palette, hovered bool) float32 {
	op, bg := float32(.5), float32(0)
	if hovered {
		op, bg = 1, 1
	}
	op = b.AnimateWith(mpCloseOpKey{}, op, 100*time.Millisecond, cssEase)
	if bg = b.AnimateWith(mpCloseBgKey{}, bg, 200*time.Millisecond, cssEase); bg > 0 {
		b.Background(p.Muted.Alpha(bg * op))
	}
	return op
}

// mpFadePresence is `transition-[opacity,color,background-color]
// duration-200` on a control Electron keeps mounted at opacity-0 and reveals
// on hover, which native mounts on demand: it fades in as it mounts and out
// as it goes, and its colors fade between states. e needs a stable key.
func mpFadePresence(e ui.Element, d time.Duration) {
	e.Transition(ui.ElementTransition{Duration: d, Ease: twDefault, Colors: true, Enter: &ui.Motion{}, Exit: &ui.Motion{}})
}

// mpDelFgKey keys the delete glyph's color fade.
type mpDelFgKey struct{}
