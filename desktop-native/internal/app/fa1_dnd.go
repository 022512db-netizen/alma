package app

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// fa1: a dragged reference chip's copy is the chip as it was painted
// (Chromium's drag image is a snapshot of the dragged <a> alone, at 0.75):
// the inline variant in a user bubble (ChatUserFg text, its wash and
// border), the card variant in a reply, at the size of the text around it,
// hovered. srcPaintChip records each chip's look; the press picks the one
// under the pointer; w8DragLayer paints that.

type fa1ChipLook struct {
	r        ui.Rect
	cur      ui.Color
	size     float32 // the surrounding text size (srcChipGeom's sz)
	hov      float32
	painted  bool
	paintSeq uint64
}

var fa1Chips struct {
	mu   sync.Mutex
	seq  uint64
	by   map[string][]fa1ChipLook
	drag fa1ChipLook
}

// fa1ChipPainted records a chip's look where it was painted (srcPaintChip).
func fa1ChipPainted(uri string, r ui.Rect, cur ui.Color, f, hov float32) {
	if uri == "" || f <= 0 {
		return
	}
	s := &fa1Chips
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.by == nil {
		s.by = map[string][]fa1ChipLook{}
	}
	s.seq++
	lk := fa1ChipLook{r: r, cur: cur, size: f / .92, hov: hov, painted: true, paintSeq: s.seq}
	list := s.by[uri]
	for i := range list {
		if list[i].r.X == r.X && list[i].r.Y == r.Y {
			list[i] = lk
			return
		}
	}
	if len(list) >= 8 { // drop the stalest
		old := 0
		for i := range list {
			if list[i].paintSeq < list[old].paintSeq {
				old = i
			}
		}
		list[old] = lk
	} else {
		list = append(list, lk)
	}
	s.by[uri] = list
}

// fa1ChipPress picks the look of the chip pressed at (x, y): the one
// painted there, else the nearest with that uri.
func fa1ChipPress(uri string, x, y float32) {
	s := &fa1Chips
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drag = fa1ChipLook{}
	best := float32(-1)
	for _, lk := range s.by[uri] {
		dx, dy := float32(0), float32(0)
		if x < lk.r.X {
			dx = lk.r.X - x
		} else if x > lk.r.X+lk.r.W {
			dx = x - lk.r.X - lk.r.W
		}
		if y < lk.r.Y {
			dy = lk.r.Y - y
		} else if y > lk.r.Y+lk.r.H {
			dy = y - lk.r.Y - lk.r.H
		}
		d := dx*dx + dy*dy
		if best < 0 || d < best || d == best && lk.paintSeq > s.drag.paintSeq {
			best, s.drag = d, lk
		}
	}
}

func fa1ChipDragLook() fa1ChipLook {
	fa1Chips.mu.Lock()
	defer fa1Chips.mu.Unlock()
	return fa1Chips.drag
}

// fa1ChipGhost paints the dragged chip's copy as the pressed chip looked.
func (a *App) fa1ChipGhost(c *ui.Context) {
	st := a.w8()
	pal := st.pal
	lk := fa1ChipDragLook()
	size, cur, hov := float32(textBody), ui.Color{}, float32(1)
	if lk.painted {
		size, cur, hov = lk.size, lk.cur, lk.hov
	}
	ch := a.srcChipOf(st.chipURI, st.chipLabel)
	g := a.srcChipGeom(&ch, size)
	ui.Box(c.Key("w8-chip-ghost")).Absolute().PassThrough().Left(st.chipX).Top(st.chipY).Size(g.w, g.h).Opacity(0.75).
		Draw(func(pt *ui.Painter, r ui.Rect) {
			srcPaintChip(pt, pal, r, &ch, &g, cur, hov)
		})
}
