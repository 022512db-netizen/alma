package app

import (
	"math"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The sidebar's "more" menu as its own window on macOS: Electron's
// moreMenuWin (electron/main.ts) showing src/pages/MoreMenuWindow.tsx, a
// transparent, frameless, non-activating panel placed above the ··· button
// and shown with showInactive(), so the menu is not cut by the main
// window's edge. Windows and Linux keep the in-window bubble
// (menus_more.go), as origin does (USE_INAPP_MORE_MENU: Wayland ignores
// window placement, and inactive transparent windows are unreliable on
// Windows); ALMA_FORCE_INAPP_MORE_MENU=1 forces it on macOS too.
//
// Here the window is a mygo flyout of the main window holding native UI
// (pmwView): it follows the main window as it moves and stays above it.
// The main window keeps the keyboard; the menu closes as Electron's does
// on the 300ms hover-out timer (both windows feed the same state), and
// also on a press anywhere else in the main window, on Escape there, when
// the main window or the popup loses the keyboard, and when an item runs.
// The window is sized to the bubble (its width from pmWidth, its height
// measured in the popup's frame, as MoreMenuWindow's ResizeObserver
// reports it) plus the transparent shadow gutter.

const (
	pmwPadTop    = 16 // SHADOW_PAD_TOP
	pmwPadX      = 16 // SHADOW_PAD_X
	pmwPadBottom = 13 // SHADOW_PAD_BOTTOM
	pmwDefaultH  = 440 - pmwPadTop - pmwPadBottom
)

// pmwHost is the popup window, as the main window drives it: the real
// mygo flyout (pmwWindow), or a test's fake.
type pmwHost interface {
	// Place sizes the window and puts it at r (the owner's window DIPs).
	Place(r mygo.Rectangle)
	Show()
	Hide()
	// Invalidate redraws the popup's content.
	Invalidate()
}

type pmwState struct {
	host    pmwHost
	pres    presence
	visible bool           // Show was asked, Hide not since
	bubH    float32        // the bubble's measured height, 0 until measured
	trig    ui.Rect        // the ··· button, in the owner's window DIPs
	ownerW  float32        // the owner's width, window DIPs
	zoom    float32        // the owner's content zoom (uiSApply), 0 = 1
	placed  mygo.Rectangle // the last Place
	winX    float32        // the window's left as placed (after any slide into the display)
	was     bool           // m.open as the main window last saw it
}

// pmwUsePopup is origin's !USE_INAPP_MORE_MENU.
func pmwUsePopup(goos string, getenv func(string) string) bool {
	return goos == "darwin" && getenv("ALMA_FORCE_INAPP_MORE_MENU") != "1"
}

// pmwHost returns the popup host, creating it on macOS once the app has
// a window; nil means the in-window bubble.
func (a *App) pmwHost() pmwHost {
	s := &a.menus.pmw
	if s.host == nil && a.win != nil && pmwUsePopup(runtime.GOOS, os.Getenv) {
		s.host = &pmwWindow{a: a}
		// The main window losing the keyboard (another app or window
		// taking it) closes the menu, as the popup's own blur does.
		a.win.OnBlur(func() { a.update(a.pmwDismiss) })
	}
	return s.host
}

// pmwDismiss closes an open menu (blur, the popup window closing).
func (a *App) pmwDismiss() {
	if a.menus.open {
		a.pmClose()
	}
}

// pmwEscape is the main window's Escape while the popup shows: it closes
// the menu, and nothing else takes the key (view.go's shortcuts).
func (a *App) pmwEscape() bool {
	if a.menus.pmw.host == nil || !a.menus.open {
		return false
	}
	a.pmClose()
	return true
}

// pmwTick closes the menu once a scheduled close is due, in whichever
// window's frame comes first.
func (a *App) pmwTick(c *ui.Context) {
	m := &a.menus
	if m.closeAt.IsZero() {
		return
	}
	if now := c.Now(); !now.Before(m.closeAt) {
		if m.open && (m.bubHover || m.btnHover) {
			// The pointer is on the bubble or the button as the close
			// falls due: a leave of one window was never matched by the
			// enter that cancels it (each window sees only its own
			// edges), so the menu stays, as hovering it means.
			m.closeAt = time.Time{}
			return
		}
		a.pmClose()
	} else {
		c.After(m.closeAt.Sub(now))
	}
}

// pmwGeometry is placeMoreMenu: the window's rectangle in the owner's
// window DIPs, the bubble centred on the button and kept inside the
// owner (the 16px gutter may stick out), its bottom on the button's top
// so the arrow's tip is GAP above it. trig and ownerW are window DIPs;
// the bubble's size is in the popup's content DIPs, which the popup
// zooms by z as the main window zooms its own (ui.fontSize, View zoom).
func pmwGeometry(trig ui.Rect, ownerW, bubbleW, bubbleH, z float32) mygo.Rectangle {
	if z <= 0 {
		z = 1
	}
	w := int(math.Ceil(float64((float32(math.Ceil(float64(bubbleW))) + 2*pmwPadX) * z)))
	h := int(math.Ceil(float64((float32(math.Ceil(float64(bubbleH))) + pmwPadTop + pmwPadBottom) * z)))
	cx := int(math.Round(float64(trig.X + trig.W/2)))
	x := cx - int(math.Round(float64(w)/2))
	lo := -int(math.Round(float64(pmwPadX*z))) + 4
	hi := int(math.Floor(float64(ownerW))) + int(math.Round(float64(pmwPadX*z))) - w - 4
	if hi >= lo {
		x = max(lo, min(x, hi))
	}
	y := int(math.Round(float64(trig.Y))) - h
	return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
}

// pmwArrowLeft is MoreMenuWindow's arrow left, in the bubble's padding
// box (the popup's content DIPs): under the button's centre, at least 8px
// in. trig and winX are window DIPs, z the popup's zoom.
func pmwArrowLeft(trig ui.Rect, winX, bubbleW, z float32) float32 {
	if z <= 0 {
		z = 1
	}
	return min(max(8, (trig.X+trig.W/2-winX)/z-pmwPadX-pmArrowW/2), bubbleW-pmArrowW-8)
}

// pmwZoom is the zoom the popup shares with the main window, 1 for none.
func (s *pmwState) pmwZoom() float32 {
	if s.zoom <= 0 {
		return 1
	}
	return s.zoom
}

// pmwPlace asks the host to place the window for the current button,
// bubble width and height, when that changed.
func (a *App) pmwPlace() {
	m := &a.menus
	s := &m.pmw
	if s.host == nil || s.trig.W == 0 || m.w == 0 {
		return
	}
	h := s.bubH
	if h <= 0 {
		h = pmwDefaultH
	}
	r := pmwGeometry(s.trig, s.ownerW, m.w, h, s.pmwZoom())
	if r == s.placed {
		return
	}
	s.placed = r
	s.winX = float32(r.X)
	s.host.Place(r)
}

// pmwMain is the main window's side, in place of the in-window bubble:
// it places and shows the popup as the menu opens, closes the menu on a
// press elsewhere in the window, and redraws the popup when the menu
// opens or closes here.
func (a *App) pmwMain(c *ui.Context, p *theme.Palette, anchor ui.Element) {
	m := &a.menus
	s := &m.pmw
	open := m.open
	if open {
		a.pmWidth(c, a.palRetro(p.Dark))
		// Bounds and Size are the zoomed content's (uiSApply's
		// ui.fontSize and View zoom); the popup is placed in the
		// window's DIPs, z of them to the content's.
		z := c.Zoom()
		b := anchor.Bounds()
		s.zoom = z
		s.trig = ui.Rect{X: b.X * z, Y: b.Y * z, W: b.W * z, H: b.H * z}
		ow, _ := c.Size()
		s.ownerW = ow * z
		a.pmwPlace()
		if !s.visible {
			s.visible = true
			s.host.Show()
		}
		if anchor.PressedOutside() {
			a.pmClose() // InAppMoreMenu's pointerdown outside the bubble and trigger
			open = false
		}
	}
	if open != s.was {
		s.was = open
		s.host.Invalidate() // the popup fades in or out
	}
}

// pmwSnap is what the main window shows of the menu's state, to redraw it
// after the popup changed it.
type pmwSnap struct {
	open, external bool
	closeAt        time.Time
	mode           string
}

func (a *App) pmwSnap() pmwSnap {
	m := &a.menus
	return pmwSnap{m.open, m.external, m.closeAt, a.sidebarMode}
}

// pmwView is the popup window's content: MoreMenuWindow, the bubble at
// the gutter's offset, fading in and out (opacity and -translate-y-1,
// 150ms ease-out) as the in-window bubble does.
func (a *App) pmwView(c *ui.Context) {
	m := &a.menus
	s := &m.pmw
	before := a.pmwSnap()
	a.pmwTick(c)
	p := a.palette(c)
	open := m.open
	shown := open // m1_pmw.go: hideMoreMenu hides at once
	// The root paints the theme's background unless told not to: the
	// gutter around the bubble (its shadow's room) stays see-through.
	c.Root().Background(ui.Transparent)
	// The popup is zoomed as the main window is (MoreMenuWindow's root
	// font size follows ui.fontSize as the main window's does).
	if z := s.pmwZoom(); c.Zoom() != z {
		c.SetZoom(z)
	}
	ui.Box(c).Fill().Children(func() {
		if !shown {
			m.bubHover = false
			return
		}
		retro := a.palRetro(p.Dark)
		w := m.w
		if w == 0 {
			w = a.pmWidth(c, retro)
		}
		wrap := ui.Column(c).Absolute().Left(pmwPadX).Top(pmwPadTop)
		v := m1PmwFade(c, s, open) // m1_pmw.go: the first open fades in
		if v < 1 {
			wrap.Opacity(v).Translate(0, -3.25*(1-v))
		}
		if !open {
			wrap.IgnoreInput(true)
		}
		hovered := wrap.Hovered()
		switch {
		case hovered && !m.bubHover && open:
			m.closeAt = time.Time{} // onMouseEnter: cancelClose
		case !hovered && m.bubHover && open:
			a.pmScheduleClose(c) // onMouseLeave: scheduleClose
		}
		m.bubHover = hovered
		wrap.Children(func() {
			// No drawn shadow: the window's 16pt gutter cut its 44pt blur
			// off square, a hard grey band down the window's side and a
			// black smear over the sidebar's foot ("这个菜单栏的阴影看起来
			// 好怪，可以去掉吗？"). Its border edges it, as in the window.
			bubble := ui.Column(c).Width(w).Padding(pmPad, pmPad, 6.5, pmPad).Gap(pmPad).Radius(8.125).
				Background(p.Popover).Border(1, p.Border)
			bubble.Children(func() {
				a.pmContent(c, p, open, retro)
				al := pmwArrowLeft(s.trig, s.winX, w, s.pmwZoom())
				ui.Icon(c, pmArrow).Size(pmArrowW, pmArrowH).TextColor(p.Border).Absolute().Left(al).Bottom(-pmArrowH)
				ui.Icon(c, pmArrow).Size(pmArrowW, pmArrowH).TextColor(p.Popover).Absolute().Left(al).Bottom(-pmArrowH + 1)
			})
			// The bubble's height sizes the window (reportSize).
			if lb := bubble.LayoutBounds(); lb.H > 0 && math.Abs(float64(lb.H-s.bubH)) > 0.5 {
				s.bubH = lb.H
				a.pmwPlace()
			}
		})
		if open && wrap.PressedOutside() {
			a.pmClose() // a press on the transparent gutter
		}
	})
	if !shown && s.visible {
		s.visible = false
		s.host.Hide()
	}
	if a.pmwSnap() != before {
		a.update(func() {}) // the main window: the ··· button, the mode, the action
	}
}

// pmwWindow is the real popup: a mygo flyout of the main window, created
// on the first open and kept, hidden, between opens.
type pmwWindow struct {
	a        *App
	win      *mygo.Window
	creating bool
	ops      []func(w *mygo.Window)
}

// run applies op to the window on the main thread, outside any frame,
// after the ones asked before it; the first creates the window.
func (h *pmwWindow) run(op func(w *mygo.Window)) {
	if w := h.win; w != nil && !w.IsDestroyed() {
		w.Update(func() {
			if !w.IsDestroyed() {
				op(w)
			}
		})
		return
	}
	h.ops = append(h.ops, op)
	if h.creating {
		return
	}
	h.creating = true
	go h.a.win.Update(h.create)
}

func (h *pmwWindow) create() {
	h.creating = false
	a := h.a
	ops := h.ops
	h.ops = nil
	if a.win == nil || a.win.IsDestroyed() {
		return
	}
	w := mygo.NewFlyout(mygo.FlyoutOptions{
		Parent:    a.win,
		Placement: mygo.PlacementTop,
		Width:     280, Height: 440, // MORE_MENU_DEFAULT_SIZE, until placed
		Hidden:  true,
		Content: ui.View(a.pmwView),
	})
	h.win = w
	a.gwTrack(w) // App.update redraws it too (gw_state.go)
	w.OnBlur(func() { a.update(a.pmwDismiss) })
	// Closed by the system or an unhandled Escape: the menu closes; the
	// next open makes a new window.
	w.OnClose(func(*mygo.CloseEvent) { a.update(a.pmwDismiss) })
	w.OnClosed(func() {
		a.update(func() {
			if h.win == w {
				h.win = nil
				a.menus.pmw.visible = false
				a.menus.pmw.placed = mygo.Rectangle{}
			}
		})
	})
	for _, op := range ops {
		op(w)
	}
}

func (h *pmwWindow) Place(r mygo.Rectangle) {
	a := h.a
	h.run(func(w *mygo.Window) {
		if a.win != nil && !a.win.IsDestroyed() {
			r = m1PmwClampY(r, a.win.ContentBounds(), a.menus.pmw.trig) // m1_pmw.go
		}
		w.SetContentSize(r.Width, r.Height)
		// The flyout goes above this rectangle, centred on it, so at its
		// left; it slides back into the display where it would cross it.
		w.SetAnchor(mygo.Rectangle{X: r.X, Y: r.Y + r.Height, Width: r.Width, Height: 1})
		x, _ := w.Position()
		if a.win != nil && !a.win.IsDestroyed() {
			a.menus.pmw.winX = float32(x - a.win.ContentBounds().X)
		}
	})
}

func (h *pmwWindow) Show() { h.run(func(w *mygo.Window) { w.ShowInactive() }) }

func (h *pmwWindow) Hide() { h.run(func(w *mygo.Window) { w.Hide() }) }

func (h *pmwWindow) Invalidate() {
	if w := h.win; w != nil && !w.IsDestroyed() {
		w.Invalidate()
	}
}
