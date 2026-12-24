package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Another computer's Alma sidebar beside one of its agents. Herdr is this
// computer's side whichever computer is picked (rc_host.go), so an agent's
// pane is built by this computer's App; opened from the agents listed in
// another computer's Alma sidebar (hds_merge.go), or with the sidebar held
// on Alma's side, the threads next to it are still that computer's.

// rcSideRoute is the chat a computer's App had open while its sidebar
// stands beside an agent: nothing in the sidebar is the open chat then.
type rcSideRoute struct {
	held          bool
	listed        bool // current was in the thread list
	current, page string
}

// rcSideKid is the other computer whose Alma sidebar the window shows
// beside an agent's pane; nil when the sidebar is the front App's own.
func (a *App) rcSideKid() *App {
	r := a.rcRoot()
	if r.rc.sel == "" || !r.hdsOn() || r.hdsSidebarOn() {
		return nil
	}
	return r.rc.kids[r.rc.sel]
}

// rcSideDo runs fn for the App whose sidebar the window shows. Beside an
// agent, another computer's has no chat open while fn runs, as this
// computer's has none: no thread row is marked, and a click on the one it
// had open opens it.
func (a *App) rcSideDo(fn func(s *App)) {
	k := a.rcSideKid()
	if k == nil {
		fn(a)
		return
	}
	k.rcSideHold()
	defer k.rcSideRelease()
	fn(k)
}

func (a *App) rcSideHold() {
	h := &a.rc.side
	if h.held {
		return
	}
	*h = rcSideRoute{held: true, listed: a.threadByID(a.current) != nil, current: a.current, page: a.cv.page}
	a.current, a.cv.page = "", ""
}

func (a *App) rcSideRelease() {
	h := &a.rc.side
	if !h.held {
		return
	}
	if h.listed && a.threadByID(h.current) == nil {
		h.current = "" // deleted from the sidebar meanwhile
	}
	a.current, a.cv.page = h.current, h.page
	*h = rcSideRoute{}
}

// rcSideLeave turns the window from the agent to this computer's Alma
// side: a chat of it is being opened from the sidebar beside the agent.
func (a *App) rcSideLeave() {
	if a.rc.parent == nil || a.rcSideKid() != a {
		return
	}
	a.rcSideRelease()
	r := a.rc.parent
	r.navigate(r.hdsSidePath(false))
}

// rcSideFrame is the part of a's frame its sidebar needs while another
// App builds the window: drags, the lead links' polls, its keys.
func (a *App) rcSideFrame(c *ui.Context, p *theme.Palette) {
	k := a.rcSideKid()
	if k == nil {
		return
	}
	k.rcSync()
	k.sidebarShown = a.sidebarShown
	a.rcSideDo(func(k *App) {
		k.w8Tick(c, p)
		k.leadFrame()
		k.sbShortcuts(c)
	})
}

// rcSideSidebar draws the window's Alma sidebar.
func (a *App) rcSideSidebar(c *ui.Context, p *theme.Palette, op float32) {
	k := a.rcSideKid()
	a.rcSideDo(func(s *App) {
		if s != a {
			s.sbFrame()
			s.sb.fv = a.sb.fv
		}
		s.sidebar(c, p, op)
	})
	if k != nil { // its edge is dragged: the layer around it is a's
		a.sb.resizing = k.sb.resizing
		if k.sb.resizing {
			a.sb.width = k.sb.width
		}
	}
}

// rcSideOverlays draws what the sidebar's rows and buttons open over the
// window, which its own App's View draws when it is the front one.
func (a *App) rcSideOverlays(c *ui.Context, p *theme.Palette) {
	if a.rcSideKid() == nil {
		return
	}
	a.rcSideDo(func(k *App) {
		k.threadMenu(c, p)
		k.trashDialog(c, p)
		k.pjOverlays(c, p)
		k.leadHandoffDialog(c, p)
		k.qwPlOverlays(c, p)
		k.rcBrowseDialog(c, p)
		k.toaster(c, p)
		k.w8DragLayer(c)
	})
}
