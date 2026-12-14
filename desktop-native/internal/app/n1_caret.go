package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// n1CaretBlinkFrame is 36857e1d's prompt-caret-blink: over 1.2s the caret
// holds 1 (0–40%), fades to .3 (40–50%), holds .3 (50–90%) and fades back
// (90–100%), each fade ease-in-out. While it holds a level nothing changes,
// so it asks for one repaint at the end of the hold (or of the blink's
// rest) instead of a frame at the display's rate.
func n1CaretBlinkFrame(pt *ui.Painter, since time.Duration) float32 {
	cyc := since % czCaretBlink
	t := float32(cyc) / float32(czCaretBlink)
	at := func(f float64) time.Duration { return time.Duration(f * float64(czCaretBlink)) }
	hold := func(until time.Duration) {
		d := until - cyc
		if rest := czCaretRest - since; rest < d {
			d = rest
		}
		pt.After(max(d, time.Millisecond))
	}
	switch {
	case t < 0.4:
		hold(at(0.4))
		return 1
	case t < 0.5:
		pt.AnimationFrameRate(30)
		return 1 - 0.7*mpCSSEaseInOut((t-0.4)/0.1) // mp_tips.go: CSS ease-in-out
	case t < 0.9:
		hold(at(0.9))
		return 0.3
	default:
		pt.AnimationFrameRate(30)
		return 0.3 + 0.7*mpCSSEaseInOut((t-0.9)/0.1)
	}
}

// n1AnimClockFPS is bcb06f2b's ANIMATION_CLOCK_FPS: the thinking orb draws
// on a ~25fps clock instead of the display's rate (mygo rounds it up to an
// even share of the display: 30 on a 120Hz or 60Hz one).
const n1AnimClockFPS = 25
