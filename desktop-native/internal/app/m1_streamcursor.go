package app

// The streaming cursor (m1): ChatMessageCard wraps the last group in
// .with-streaming-cursor while an assistant message streams and that group
// is a standalone tool (Task, TaskOutput, AttemptCompletion, Generative UI,
// a tool call), and its ::after is a block '▎' under it: margin-top 8px,
// text-primary, weight 400, streamingCursorPulse 1.2s ease-in-out
// infinite (opacity .4 → .9 → .4, scaleY 1 → 1.05 → 1 around the block's
// centre), never paused behind another app. Under reduced motion it holds
// opacity .6.
//
// The glyph is drawn as its box: U+258E is the left quarter of the
// monospace fallback's cell (.602em advance) and spans its ascent and
// descent (about 1.17em), centred in the 1.5 line box.

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	m1StreamCursorPeriod        = 1200 * time.Millisecond
	m1StreamCursorFPS           = 30
	m1StreamCursorFPSBackground = d1ClockInactiveFPS
)

var m1CSSEaseInOut = ui.CubicBezier(.42, 0, .58, 1)

// m1StreamCursorAt is streamingCursorPulse at progress t of a period.
func m1StreamCursorAt(t float32) (op, sy float32) {
	k := t * 2
	if k > 1 {
		k = 2 - k
	}
	e := m1CSSEaseInOut(k)
	return .4 + .5*e, 1 + .05*e
}

// m1StreamCursor is the ::after block, built as the column's next child:
// the column's 6.5 gap is its margin-top.
func m1StreamCursor(c *ui.Context, p *theme.Palette) {
	const lh = textBody * 1.5
	b := ui.Box(c.Key("m1-stream-cursor")).Height(lh).PassThrough()
	still := c.Preferences().ReduceMotion
	fps := float32(m1StreamCursorFPS)
	if !d1Active(c) {
		fps = m1StreamCursorFPSBackground
	}
	col := p.Primary
	// Sample the pulse inside Draw so the cursor repaints via repaintParts
	// instead of rebuilding the entire window on LoopFrame (Discord: tangcuyu).
	b.Draw(func(pt *ui.Painter, r ui.Rect) {
		op, sy := float32(.6), float32(1)
		if !still {
			n := p3ClockSince(pt.Now())
			t := float32(n%int64(m1StreamCursorPeriod)) / float32(m1StreamCursorPeriod)
			op, sy = m1StreamCursorAt(t)
			pt.AnimationFrameRate(fps)
		}
		w, h := float32(textBody*.602/4), textBody*1.17*sy
		cy := r.Y + r.H/2
		pt.Fill(ui.Rect{X: r.X, Y: cy - h/2, W: w, H: h}, col.Alpha(float32(col.A)/255*op), 0)
	})
}
