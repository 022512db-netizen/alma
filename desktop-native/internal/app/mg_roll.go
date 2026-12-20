package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// mgRoll is a live number that rolls: a character that changes slides up
// and out as the new one comes up from below, softened by a little blur,
// so a ticking clock or count reads as one moving value rather than a
// redrawn label. Places are counted from the right, so "9s" to "10s" rolls
// the 9 into a 0 and lets the 1 arrive; digits are tabular so the row
// keeps its width. Reduced motion keeps the crossfade without the travel.
//
// The roll paints on the endless animations' frames (30 a second), and
// only the number paints again (a Draw callback asking for its next frame,
// ui.Painter.After): the view is not built for it. The clocks it shows tick
// every second for as long as an agent or a thread works, so a quarter of
// every second rolled; built for each of its frames, a working agent's
// window rebuilt, laid out and painted whole ~8 more times a second, every
// row of a long agents list with it (and ~55 a second at 120 Hz before it
// went on the loop grid, X: @stlomib, "多个任务agent执行时 … alma cpu占用持续超
// 100%"). At rest the number is text as any other.
const mgRollDur = 260 * time.Millisecond

var mgRollEase = hdcEaseOut // cubic-bezier(.23, 1, .32, 1)

type mgRollPlace struct {
	cur, prev rune
	at        time.Time
}

type mgRollKey struct{}

func mgRoll(c *ui.Context, key any, text string, size, lh float32, fg ui.Color) ui.Element {
	rs := []rune(text)
	row := ui.Row(c.Key(key)).AlignItems(ui.Center).Shrink(0)
	places := ui.Local(row, mgRollKey{}, func() map[int]*mgRollPlace { return map[int]*mgRollPlace{} })
	now := c.Now()
	reduce := c.Preferences().ReduceMotion
	h := size * lh
	// One value to assistive tech, not a glyph per place mid-roll.
	row.Height(h).Role(ui.RoleText).Label(text).Children(func() {
		for i, r := range rs {
			place := len(rs) - i
			st := (*places)[place]
			if st == nil {
				st = &mgRollPlace{cur: r}
				(*places)[place] = st
			} else if st.cur != r {
				st.prev, st.cur, st.at = st.cur, r, now
			}
			if !st.at.IsZero() && now.Sub(st.at) >= mgRollDur {
				st.at = time.Time{}
			}
			cell := ui.Box(c.Key(place)).Height(h).ClipY().Shrink(0)
			if st.at.IsZero() {
				cell.Children(func() {
					ui.Text(c.Key("new"), string(st.cur)).FontSize(size).LineHeight(lh).FontFeatures("tnum").TextColor(fg).Role(ui.RoleNone)
				})
				continue
			}
			// Rolling: the cell takes the new glyph's width, and paints the
			// two glyphs where the roll has them as each frame paints.
			cur, prev, at := string(st.cur), string(st.prev), st.at
			span := func(ch string) ui.Span { return ui.Span{Text: ch, Size: size, Features: "tnum", Color: fg} }
			w, _ := c.MeasureText(0, span(cur))
			tick := d1ClockTickOf(c) // 100ms behind another app, as LoopFrame's
			if d1Active(c) {
				tick = time.Second / d1LoopFPS
			}
			cell.Width(w).Draw(func(p *ui.Painter, box ui.Rect) {
				now := p.Now()
				t := float32(1)
				if el := now.Sub(at); el < mgRollDur {
					t = mgRollEase(float32(el) / float32(mgRollDur))
					p.After(min(tick-time.Duration(now.UnixNano()%int64(tick)), mgRollDur-el))
				}
				p.Clip(box, 0, func() {
					glyph := func(ch string, y, op float32) {
						if op <= 0 {
							return
						}
						if reduce {
							y = 0
						}
						_, gh := p.MeasureText(0, span(ch))
						p.Alpha(op, func() { p.RichText(box.X, box.Y+(h-gh)/2+y, 0, span(ch)) })
					}
					if t < 1 {
						glyph(prev, -t*h*.6, 1-t)
					}
					glyph(cur, (1-t)*h*.6, t)
				})
			})
		}
	})
	return row
}
