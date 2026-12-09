package app

// Context submenus (m1): Radix ContextMenu.SubContent as the sidebar's
// thread menu opens it, side "right", align "start", against its
// SubTrigger, with floating-ui's flip (to the left, the side with less
// overflow when neither fits) and shift (up into the window at the
// bottom). It moves as every menu does (menuPop, motion.go): grown from
// its trigger's side, sliding in from it.

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A submenu closed with none after it (an item without one hovered, the
// whole menu closed) plays its exit: the sidebar keeps building it as a
// ghost, by its old key, where it was, ignoring the pointer, until it is
// gone. One that another submenu replaces goes at once: its exit played on
// under the new one's enter, and a pointer run down the menu stacked two
// or three of them (X: @Xezn_w). Opened again on its way out, it turns
// round where it is (menuPop).

type m1SubState struct {
	key  string
	pres presence
	x, y float32 // where the open one was placed
	ox   float32 // the side it grows from: 0 opened right, 1 flipped left

	ghost      string // the submenu leaving, "" if none
	ghostPres  presence
	ghostX, gY float32
	ghostOX    float32
}

var m1Subs = map[string]*m1SubState{}

// m1SubFlip is the submenu's x and slide for a sw-wide submenu whose
// right-side x is x, beside trig in a ww-wide window: right if it fits,
// else the side that overflows less. left reports the flip.
func m1SubFlip(ww, sw, x float32, trig ui.Rect) (nx, dx float32, left bool) {
	over := x + sw - ww
	if over <= 0 {
		return x, -slide, false
	}
	lx := trig.X - (x - (trig.X + trig.W)) - sw
	if -lx < over {
		return lx, slide, true
	}
	return x, -slide, false
}

// m1SubAt returns menu id's submenu state at this build, key the open
// submenu ("" for none): closing starts the old one's exit, a sibling
// replaces it at once.
//
// The state lives until m1SubReset, when the menu is gone, never by the
// time since the last build: an idle window draws only now and then (the
// composer's caret every 530ms), and a submenu that took such a gap for a
// reopen replayed its enter, from opacity 0, on every one of them.
func m1SubAt(id, key string) *m1SubState {
	st := m1Subs[id]
	if st == nil {
		st = &m1SubState{}
		m1Subs[id] = st
	}
	if st.key != key {
		switch {
		case key != "" && key == st.ghost:
			// Back to the one leaving: it turns round.
			st.pres, st.x, st.y, st.ox = st.ghostPres, st.ghostX, st.gY, st.ghostOX
			st.ghost = ""
		case key == "" && st.key != "" && st.pres.was:
			st.ghost, st.ghostPres, st.ghostX, st.gY, st.ghostOX = st.key, st.pres, st.x, st.y, st.ox
			st.pres = presence{}
		default:
			st.ghost = "" // a sibling takes its place: nothing leaves under it
			st.pres = presence{}
		}
		st.key = key
	}
	return st
}

// m1SubPlace places the open submenu sp (key, opened from trig, at x, y
// on the right) of menu id and plays its enter.
func m1SubPlace(c *ui.Context, id, key string, sp ui.Element, trig ui.Rect, x, y float32) {
	st := m1SubAt(id, key)
	ww, wh := c.Size()
	b := sp.LayoutBounds()
	if b.W <= 0 {
		// Not laid out yet: keep it unseen for the frame that measures it.
		sp.Opacity(0)
		c.AnimationFrame()
		return
	}
	nx, dx, left := m1SubFlip(ww, b.W, x, trig)
	if y+b.H > wh {
		y = max(0, wh-b.H)
	}
	sp.Left(nx).Top(y)
	st.x, st.y = nx, y
	st.pres.shown(true)
	// It grows from its trigger: the side it opens on, the top it shares.
	st.ox = 0
	if left {
		st.ox = 1
	}
	st.pres.menuPop(sp, true, dx, 0, st.ox, 0)
}

// m1SubGone tells menu id's submenu is not open this frame.
func m1SubGone(id string) { m1SubAt(id, "") }

// m1SubReset forgets menu id's submenu once the menu itself is gone
// (its exit played): the next menu opens with nothing leaving.
func m1SubReset(id string) { delete(m1Subs, id) }

// m1SbSubGhost builds the sidebar thread menu's leaving submenu, if any,
// for thread t. Call it after the open one is placed.
func (a *App) m1SbSubGhost(c *ui.Context, p *theme.Palette, t *api.Thread) {
	st := m1Subs["sb"]
	if st == nil || st.ghost == "" {
		return
	}
	if !st.ghostPres.shown(false) {
		st.ghost = ""
		return
	}
	s := &a.sb
	open := s.subOpen
	s.subOpen = st.ghost
	sp := a.sbSubMenu(c, p, t, st.ghostX, st.gY)
	if s.subOpen == st.ghost {
		s.subOpen = open
	}
	sp.IgnoreInput(true)
	st.ghostPres.menuPop(sp, false, 0, 0, st.ghostOX, 0)
	if !st.ghostPres.leaving {
		st.ghost = ""
	}
}
