package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// mgRollCellW is the width of a character's cell. A space alone is a line's
// trailing space, 0 wide ("5 out of 9" read "5outof9"): it takes the room
// it has between two others.
func mgRollCellW(c *ui.Context, r rune, span func(string) ui.Span) float32 {
	if r != ' ' {
		w, _ := c.MeasureText(0, span(string(r)))
		return w
	}
	with, _ := c.MeasureText(0, span("0 0"))
	without, _ := c.MeasureText(0, span("00"))
	return with - without
}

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
	span := func(ch string) ui.Span { return ui.Span{Text: ch, Size: size, Features: "tnum", Color: fg} }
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
				if st.cur == ' ' {
					cell.Width(mgRollCellW(c, ' ', span))
					continue
				}
				cell.Children(func() {
					ui.Text(c.Key("new"), string(st.cur)).FontSize(size).LineHeight(lh).FontFeatures("tnum").TextColor(fg).Role(ui.RoleNone)
				})
				continue
			}
			// Rolling: the cell takes the new glyph's width, and paints the
			// two glyphs where the roll has them as each frame paints.
			cur, prev, at := string(st.cur), string(st.prev), st.at
			w := mgRollCellW(c, st.cur, span)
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

// mgClock is mgRoll of a clock: format's reading of the time since since,
// a new one each second. Each second only the clock paints again (a Draw
// callback asking for the next second, ui.Painter.After), rolling the
// places that changed as mgRoll does: the view is built again only when
// the reading takes another shape (next: how long after d until it may, 0
// for never), as a tick of hdcTick built the whole window every second for
// as long as an agent works, every row of a long agents list with it. A
// clock takes the same room each second between those (its digits are
// tabular). While assistive technology reads the window it is mgRoll, built
// each second, so the value read is the one shown.
func mgClock(c *ui.Context, key any, since time.Time, format func(time.Duration) string, next func(time.Duration) time.Duration, size, lh float32, fg ui.Color) ui.Element {
	d := c.Now().Sub(since)
	text := format(d)
	if c.Accessible() {
		c.After(time.Second - d%time.Second + 5*time.Millisecond) // hdcTick, on the frame's clock
		return mgRoll(c, key, text, size, lh, fg)
	}
	if n := next(d); n > 0 {
		c.After(n)
	}
	shape := []rune(text)
	row := ui.Row(c.Key(key)).AlignItems(ui.Center).Shrink(0)
	places := ui.Local(row, mgRollKey{}, func() map[int]*mgRollPlace { return map[int]*mgRollPlace{} })
	glyphs := ui.Local(row, mgClockGlyphsKey{}, func() mgClockGlyphs { return mgClockGlyphs{} })
	reduce := c.Preferences().ReduceMotion
	h := size * lh
	span := func(ch string) ui.Span { return ui.Span{Text: ch, Size: size, Features: "tnum", Color: fg} }
	w := float32(0)
	ws := make([]float32, len(shape)) // each place's, as mgRoll's text cells take it
	for i, r := range shape {
		ws[i] = mgRollCellW(c, r, span)
		w += ws[i]
	}
	tick := d1ClockTickOf(c) // 100ms behind another app, as LoopFrame's
	if d1Active(c) {
		tick = time.Second / d1LoopFPS
	}
	row.Height(h).Width(w).Role(ui.RoleText).Label(text).Draw(func(p *ui.Painter, box ui.Rect) {
		now := p.Now()
		d := now.Sub(since)
		rs := []rune(format(d))
		wait := time.Second - d%time.Second + 5*time.Millisecond // the next reading
		if d < 0 {
			wait = -d + 5*time.Millisecond
		}
		if len(rs) != len(shape) {
			// Another shape is the build's (c.After above) to lay out; till
			// it lands the box keeps the one it was built with.
			rs = shape
		}
		x := box.X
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
					wait = min(wait, tick-time.Duration(now.UnixNano()%int64(tick)), mgRollDur-el)
				} else {
					st.at = time.Time{}
				}
			}
			cw := ws[i]
			glyph := func(ch rune, y, op float32) {
				if op <= 0 {
					return
				}
				if reduce {
					y = 0
				}
				// Laid out as Text lays it out (its line height, the
				// theme's font), it stands where mgRoll's text does.
				l := glyphs.of(p, ch, size, lh)
				if op >= 1 {
					p.TextLayout(l, x, box.Y+y, fg)
					return
				}
				p.Alpha(op, func() { p.TextLayout(l, x, box.Y+y, fg) })
			}
			if t >= 1 {
				glyph(r, 0, 1)
			} else {
				p.Clip(ui.Rect{X: x, Y: box.Y, W: cw, H: h}, 0, func() {
					glyph(st.prev, -t*h*.6, 1-t)
					glyph(r, (1-t)*h*.6, t)
				})
			}
			x += cw
		}
		p.After(wait)
	})
	return row
}

type mgClockGlyphsKey struct{}

// mgClockGlyphs are a clock's characters shaped once, for the font they
// were shaped in: a clock paints a few each second.
type mgClockGlyphs struct {
	font ui.Font
	m    map[rune]*ui.TextLayout
}

func (g *mgClockGlyphs) of(p *ui.Painter, r rune, size, lh float32) *ui.TextLayout {
	f := ui.Font{Family: p.Theme().Font, Size: size, Features: "tnum", LineHeight: lh}
	if g.font != f || g.m == nil {
		g.font, g.m = f, map[rune]*ui.TextLayout{}
	}
	l := g.m[r]
	if l == nil {
		l = ui.ShapeText(string(r), f, 0)
		g.m[r] = l
	}
	return l
}
