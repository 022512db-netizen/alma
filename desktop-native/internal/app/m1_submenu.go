package app

// Context submenus (m1): Radix ContextMenu.SubContent as the sidebar's
// thread menu opens it, side "right", align "start", against its
// SubTrigger, with floating-ui's flip (to the left, the side with less
// overflow when neither fits) and shift (up into the window at the
// bottom), and shadcn's ContextMenuSubContent classes: animate-in
// fade-in-0 zoom-in-95 plus slide-in-from-left-2 on the right side or
// slide-in-from-right-2 on the left, 150ms ease, scaled around its centre
// (recorded: m1-out/ref/motion.json, wide-sub-open).

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A closed submenu plays animate-out (fade-out-0 zoom-out-95, 150ms ease,
// no slide), as recorded when another item of the menu is hovered: the
// sidebar keeps building it as a ghost, by its old key, where it was,
// ignoring the pointer, until it is gone. It goes on while a newly hovered
// submenu enters, and when the whole menu closes.

type m1SubState struct {
	key  string
	pres presence
	x, y float32 // where the open one was placed

	ghost      string // the submenu leaving, "" if none
	ghostPres  presence
	ghostX, gY float32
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
// submenu ("" for none): a change of key starts the old one's exit.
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
			st.pres, st.x, st.y = st.ghostPres, st.ghostX, st.gY
			st.ghost = ""
		case st.key != "" && st.pres.was:
			st.ghost, st.ghostPres, st.ghostX, st.gY = st.key, st.pres, st.x, st.y
			st.pres = presence{}
		default:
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
	nx, dx, _ := m1SubFlip(ww, b.W, x, trig)
	if y+b.H > wh {
		y = max(0, wh-b.H)
	}
	sp.Left(nx).Top(y)
	st.x, st.y = nx, y
	st.pres.shown(true)
	// The recorded transform-origin is the submenu's centre (52px 72.5px
	// on a 104x145 submenu).
	st.pres.radix(sp, true, dx, 0, .5, .5)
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
	st.ghostPres.radix(sp, false, 0, 0, .5, .5)
	if !st.ghostPres.leaving {
		st.ghost = ""
	}
}
