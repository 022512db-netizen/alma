package app

// The thread title's delete dust (w8), titleDeleteDust.ts: each batch of
// characters the typewriter deletes disintegrates where it stood. A ghost
// of the removed glyphs lifts by .45em, blurs to 2.5px and fades from .75
// over 240ms cubic-bezier(.3,0,.55,1), while 2+2n (at most 10) text-colored
// specks of 1.2-2.5px scatter up and slightly left, from .85 to 0 and
// scale 1 to .25, over 300-560ms cubic-bezier(.16,1,.3,1). Nothing bursts
// while the title is still truncated (its glyphs are behind the ellipsis).
// The ghost's blur is drawn as two spread, fainter copies.

import (
	"math/rand/v2"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	w8DustGhostDur = 240 * time.Millisecond
	w8DustMaxDur   = 560 * time.Millisecond
)

type w8DustDot struct {
	size, fx, fy, dx, dy float32 // fx: 0..1 of the removed width from the right; fy: -.5..5 of .7em
	dur                  time.Duration
}

type w8DustBurst struct {
	at            time.Time
	kept, removed string
	dots          []w8DustDot
}

// w8Dust is every title's live bursts, by thread id.
var w8Dust = map[string][]w8DustBurst{}

// w8DustStep spawns the burst of the characters the typewriter's step just
// removed from before (the text shown before it); wasDel tells the step
// began in the delete phase.
func w8DustStep(id string, s *m1TitleAnim, before string, wasDel bool, now time.Time) {
	if !wasDel {
		return
	}
	kept := ""
	if s.phase == m1TitleDeleting {
		kept = s.shown
	}
	if len(kept) >= len(before) || before[:len(kept)] != kept {
		return
	}
	removed := before[len(kept):]
	n := min(2+2*len([]rune(removed)), 10)
	b := w8DustBurst{at: now, kept: kept, removed: removed, dots: make([]w8DustDot, n)}
	for i := range b.dots {
		b.dots[i] = w8DustDot{
			size: 1.2 + rand.Float32()*1.3,
			fx:   rand.Float32(),
			fy:   rand.Float32() - .5,
			dx:   rand.Float32() - .65,
			dy:   rand.Float32(),
			dur:  300*time.Millisecond + time.Duration(rand.Float32()*260)*time.Millisecond,
		}
	}
	if len(w8Dust[id]) > 14 { // MAX_OVERLAY_CHILDREN's safety valve
		return
	}
	w8Dust[id] = append(w8Dust[id], b)
}

// w8DustPainter is the painter of thread id's live bursts on its title
// element, nil when none; it drops the finished ones and keeps frames
// coming while any plays.
func w8DustPainter(c *ui.Context, p *theme.Palette, id string, centered bool) func(pt *ui.Painter, r ui.Rect) {
	bs := w8Dust[id]
	if len(bs) == 0 {
		return nil
	}
	now := c.Now()
	live := bs[:0]
	for _, b := range bs {
		if now.Sub(b.at) < w8DustMaxDur {
			live = append(live, b)
		}
	}
	if len(live) == 0 {
		delete(w8Dust, id)
		return nil
	}
	w8Dust[id] = live
	c.AnimationFrame()
	col := p.Foreground
	return func(pt *ui.Painter, r ui.Rect) {
		size := float32(textSm)
		lh := size * lhSm
		for _, b := range live {
			full, _ := pt.MeasureText(0, ui.Span{Text: b.kept + b.removed, Size: size, Weight: 500})
			if full > r.W+1 || full == 0 {
				continue // still truncated: behind the ellipsis
			}
			kw, _ := pt.MeasureText(0, ui.Span{Text: b.kept, Size: size, Weight: 500})
			rw := full - kw
			left := r.X
			if centered {
				left = r.X + (r.W-full)/2
			}
			top := r.Y + (r.H-lh)/2
			el := now.Sub(b.at)
			if el < w8DustGhostDur {
				k := w8DustBez(.3, 0, .55, 1, float32(el)/float32(w8DustGhostDur))
				a := .75 * (1 - k)
				y := top - size*.45*k
				blur := 2.5 * k
				if blur > .3 {
					for _, dx := range [2]float32{-blur / 2, blur / 2} {
						pt.RichText(left+kw+dx, y, 0, ui.Span{Text: b.removed, Size: size, Weight: 500, Color: col.Alpha(a * .35)})
					}
					a *= .55
				}
				pt.RichText(left+kw, y, 0, ui.Span{Text: b.removed, Size: size, Weight: 500, Color: col.Alpha(a)})
			}
			midY := top + lh/2
			for _, d := range b.dots {
				if el >= d.dur {
					continue
				}
				k := w8DustBez(.16, 1, .3, 1, float32(el)/float32(d.dur))
				sc := d.size * (1 - .75*k)
				x := left + full - d.fx*rw + d.dx*size*1.1*k
				y := midY + d.fy*size*.7 - (size*.4+d.dy*size*.9)*k
				pt.Fill(ui.Rect{X: x + (d.size-sc)/2, Y: y + (d.size-sc)/2, W: sc, H: sc}, col.Alpha(.85*(1-k)), sc/2)
			}
		}
	}
}

// w8DustBez is cubic-bezier(x1,y1,x2,y2) at t.
func w8DustBez(x1, y1, x2, y2, t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	bz := func(a, b, u float32) float32 { return 3*a*u*(1-u)*(1-u) + 3*b*u*u*(1-u) + u*u*u }
	lo, hi := float32(0), float32(1)
	for range 24 {
		m := (lo + hi) / 2
		if bz(x1, x2, m) < t {
			lo = m
		} else {
			hi = m
		}
	}
	return bz(y1, y2, (lo+hi)/2)
}
