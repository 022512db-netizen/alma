package app

// useLiveHeightFloor on the assistant message's body: while it streams,
// its box never gets shorter than the tallest its content has been, so a
// bottom-anchored thread doesn't bounce when something in it shrinks
// mid-turn:
//   - the slack under the content is capped at 40% of the list's height:
//     a bigger drop brings the floor to content + cap;
//   - when the stream ends the floor eases down to 0 over 240ms
//     (ease-out), but a shrink of the content in that window (the fold of
//     the activity segment), or in the frame that ended it, drops it at
//     once.
//
// w5Floor takes the box (the message's column) and w5FloorContent the
// content inside it (the parts column), whose height the floor follows.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

const (
	w5FloorRelease = 240 * time.Millisecond
	w5FloorSlack   = 0.4
)

type w5FloorState struct {
	m map[string]*w5FloorBox
}

type w5FloorBox struct {
	box     ui.Element
	live    bool
	floor   float32
	seen    float32 // the content's height last observed
	relAt   time.Time
	relFrom float32
}

func (a *App) w5FloorOf(id string) *w5FloorBox {
	st := &a.w5().floor
	if st.m == nil {
		st.m = map[string]*w5FloorBox{}
	}
	f := st.m[id]
	if f == nil {
		if len(st.m) > 64 {
			for k, v := range st.m {
				if !v.live && v.relAt.IsZero() {
					delete(st.m, k)
				}
			}
		}
		f = &w5FloorBox{}
		st.m[id] = f
	}
	return f
}

// w5Floor is the box whose height is held.
func (a *App) w5Floor(m *api.Message, streaming bool, box ui.Element) ui.Element {
	if f := a.w5().floor.m[m.ID]; f != nil || streaming {
		a.w5FloorOf(m.ID).box = box
	}
	return box
}

// w5FloorContent is the content inside the box: it moves the floor and
// sets the box's min height.
func (a *App) w5FloorContent(c *ui.Context, ts *threadState, m *api.Message, streaming bool, content ui.Element) ui.Element {
	st := &a.w5().floor
	f := st.m[m.ID]
	if f == nil || f.box == (ui.Element{}) {
		return content
	}
	box := f.box
	f.box = ui.Element{}
	h := content.Bounds().H
	drop := func() { delete(st.m, m.ID) }
	switch {
	case streaming:
		f.live, f.relAt = true, time.Time{}
		if h > 0 {
			f.seen = h
			if h > f.floor {
				f.floor = h
			} else {
				vp := float32(a.w5().winH)
				if ts != nil {
					if _, _, v := ts.list.Metrics(); v > 0 {
						vp = float32(v)
					}
				}
				if slack := w5FloorSlack * vp; f.floor-h > slack {
					f.floor = h + slack
				}
			}
		}
		box.MinHeight(f.floor)
	case f.live:
		// The turn ended: a shrink seen now drops the floor at once.
		f.live = false
		if f.floor == 0 || h < f.seen-.5 {
			drop()
			return content
		}
		f.relAt, f.relFrom, f.seen = c.Now(), f.floor, h
		box.MinHeight(f.floor)
		c.AnimationFrame()
	case !f.relAt.IsZero():
		el := c.Now().Sub(f.relAt)
		if h < f.seen-.5 || el >= w5FloorRelease+50*time.Millisecond {
			drop()
			return content
		}
		f.seen = h
		t := min(1, float32(el)/float32(w5FloorRelease))
		k := ui.CubicBezier(0, 0, .58, 1)(t) // CSS ease-out
		box.MinHeight(f.relFrom * (1 - k))
		c.AnimationFrame()
	default:
		drop()
	}
	return content
}
