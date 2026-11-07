package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// sxSettingsChip is SettingsWindowChip: while the Settings window is open,
// both sidebar footers show a rounded-full "Settings" pill (ml-1, the
// project footer's pill look) that brings the window back to the front.
func (a *App) sxSettingsChip(c *ui.Context, p *theme.Palette) {
	if !a.settingsOpen {
		return
	}
	label := i18n.T("settings.title", "Settings")
	ui.Box(c).Width(3.25).Shrink(0) // ml-1
	b := ui.ButtonBase(c.Key("sxSettingsChip")).Shrink(0).Gap(4.875).AlignItems(ui.Center).
		Label(label).Tooltip(i18n.T("sidebar.settingsWindowOpen", "Settings is open — bring it to the front"))
	a.sbmoPillLook(c, p, b, siSettings, label)
	if b.Clicked() {
		a.showSettings("", a.settingsAnchor)
	}
}

// sxStickyNow is ProjectSidebar's updateStickyHeader, decided in the frame
// it shows: the group headers' tops as the last frame laid them out are
// moved by what the user scrolled since (the tracked offset against the
// one the list laid out at), so the pinned header switches with the
// scroll, not a frame after it.
//
// As Electron: the candidate is the last header whose top reached the
// rows' start (start <= scrollTop, the pt-1 above the rows), dropped while
// its top is still at or below the scroller's top, or while its project is
// collapsed or empty. The next header is never pushed against the pinned
// one: it slides under it (z-30) until it becomes the candidate.
func (a *App) sxStickyNow() string {
	s := &a.sb
	x := &s.mo.x
	if a.sidebarMode != "project" || !a.sidebarShown || s.mo.projScroll.Y <= 0 || x.listB.H == 0 {
		return ""
	}
	f, l := s.projList.Visible()
	if l < f || f < 0 || f >= len(s.projItems) {
		return ""
	}
	laid, _, _ := s.projList.Metrics()
	shift := s.mo.projScroll.Y - float32(laid)
	if shift > x.listB.H || -shift > x.listB.H {
		shift = 0 // a jump: the old tops say nothing; settle next frame
	}
	top := func(id string) (float32, bool) {
		seen, ok := x.hdr[id]
		if !ok || seen.frame+1 != x.frame {
			return 0, false
		}
		return seen.y - shift, true
	}
	cand := -1
	for i := f; i <= l && i < len(s.projItems); i++ {
		it := &s.projItems[i]
		if it.kind != sbPKHeader || it.g >= len(s.proj.groups) {
			continue
		}
		y, ok := top(s.proj.groups[it.g].id)
		if !ok {
			continue
		}
		if y > x.listB.Y+3.25 {
			break
		}
		cand = it.g
	}
	if cand < 0 {
		it := &s.projItems[f]
		if it.kind == sbPKHeader || it.g >= len(s.proj.groups) {
			return "" // the first header in view has not reached the top
		}
		cand = it.g // the header of the first row's group is above the list
	}
	g := &s.proj.groups[cand]
	if y, ok := top(g.id); ok && y >= x.listB.Y {
		return ""
	}
	if s.projCollapsed[g.id] || len(g.threads) == 0 {
		return ""
	}
	return g.id
}

// sxMotionPolish turns back on the row motion sidebar_sbmo.go plays over
// Electron's (exit folds, the new row's unfold, the batch stagger). Off:
// rows move as Sidebar.tsx moves them — a deleted row smokes in place for
// MESSAGE_SMOKE_DURATION_MS, a row removed otherwise (archive, remote
// delete, batch delete) holds still and inert as long, and then the rows
// under it jump; a new row just appears.
const sxMotionPolish = false

// sxMarkStatic marks a batch-deleted row: handleBatchDelete only calls
// markThreadDeleting, so its snapshot holds still rather than smoking.
func sxMarkStatic(mo *sbMotion, id string) {
	if mo.x.static == nil {
		mo.x.static = map[string]bool{}
	}
	mo.x.static[id] = true
}

// sxTakeStatic reports and forgets whether id was batch-deleted.
func sxTakeStatic(mo *sbMotion, id string) bool {
	if !mo.x.static[id] {
		return false
	}
	delete(mo.x.static, id)
	return true
}
