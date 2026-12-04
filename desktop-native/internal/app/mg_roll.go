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
// The roll draws on the endless animations' frames (ui's LoopFrame, 30 a
// second, 10 behind another app), not one a refresh: the clocks it shows
// tick every second for as long as an agent or a thread works, so a quarter
// of every second rolled, and every frame of a roll builds, lays out and
// paints the whole window again. At 120 Hz a working agent's clock alone
// kept the window rebuilding ~55 times a second where its spinner and
// shimmer ask for 30 (X: @stlomib, "多个任务agent执行时 … alma cpu占用持续超
// 100%").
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
			t := float32(1)
			if !st.at.IsZero() {
				if el := now.Sub(st.at); el < mgRollDur {
					t = mgRollEase(float32(el) / float32(mgRollDur))
					c.LoopFrame()
				} else {
					st.at = time.Time{}
				}
			}
			cell := ui.Box(c.Key(place)).Height(h).ClipY().Shrink(0)
			cell.Children(func() {
				glyph := func(k string, ch rune, y, op float32) {
					g := ui.Text(c.Key(k), string(ch)).FontSize(size).LineHeight(lh).FontFeatures("tnum").TextColor(fg).Opacity(op).Role(ui.RoleNone)
					if reduce {
						return
					}
					if y != 0 {
						g.Translate(0, y)
					}
					if b := (1 - op) * 1.6; b > .05 {
						g.Blur(b)
					}
				}
				if t < 1 {
					ui.Box(c.Key("old")).Absolute().Left(0).Top(0).Children(func() {
						glyph("g", st.prev, -t*h*.6, 1-t)
					})
				}
				glyph("new", st.cur, (1-t)*h*.6, t)
			})
		}
	})
	return row
}
