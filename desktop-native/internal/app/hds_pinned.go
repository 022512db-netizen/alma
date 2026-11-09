package app

// Pinned herdr chats: a conversation pinned from its context menu sits in
// a Pinned section at the top of the sidebar, in the order it was pinned,
// whatever its agent is doing; it leaves Needs you, Working, Settled and
// its workspace group while pinned (its row still shows what it is doing).
// Pins are remembered per computer (alma.herdr.pinned.<host>) and a pin
// whose tab herdr no longer has is dropped.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func hdsPinnedKey(host string) string { return "alma.herdr.pinned." + host }

// hdsPinnedTabs is host's pinned tab ids, in the order they were pinned.
func (a *App) hdsPinnedTabs(host string) []string {
	s := &a.hds
	if s.pinned == nil {
		s.pinned = map[string][]string{}
	}
	if v, ok := s.pinned[host]; ok {
		return v
	}
	var v []string
	artPrefGet(hdsPinnedKey(host), &v)
	s.pinned[host] = v
	return v
}

func (a *App) hdsIsPinned(host, tab string) bool {
	for _, id := range a.hdsPinnedTabs(host) {
		if id == tab {
			return true
		}
	}
	return false
}

// hdsSetPinned pins tab on host (last in the section) or unpins it.
func (a *App) hdsSetPinned(host, tab string, on bool) {
	if host == "" || tab == "" {
		return
	}
	var next []string
	for _, id := range a.hdsPinnedTabs(host) {
		if id != tab {
			next = append(next, id)
		}
	}
	if on {
		next = append(next, tab)
	}
	a.hds.pinned[host] = next
	artPrefSet(hdsPinnedKey(host), next)
}

// hdsPrunePins drops the pins of tabs a live snapshot no longer has.
func (a *App) hdsPrunePins(host string, snap herdr.Snapshot) {
	pins := a.hdsPinnedTabs(host)
	var keep []string
	for _, id := range pins {
		if snap.FindTab(id) != nil {
			keep = append(keep, id)
		}
	}
	if len(keep) != len(pins) {
		a.hds.pinned[host] = keep
		artPrefSet(hdsPinnedKey(host), keep)
	}
}

// hdsSplitPinned takes the pinned conversations out of rows, in pin order.
func hdsSplitPinned(pins []string, rows []herdr.Conversation) (pinned, rest []herdr.Conversation) {
	if len(pins) == 0 {
		return nil, rows
	}
	at := make(map[string]int, len(pins))
	for i, id := range pins {
		at[id] = i
	}
	slot := make([]*herdr.Conversation, len(pins))
	for i := range rows {
		if j, ok := at[rows[i].Tab.ID]; ok {
			slot[j] = &rows[i]
			continue
		}
		rest = append(rest, rows[i])
	}
	for _, cv := range slot {
		if cv != nil {
			pinned = append(pinned, *cv)
		}
	}
	return pinned, rest
}

// hdsPinnedSection is the Pinned section: its rows, undimmed, across spaces.
func (a *App) hdsPinnedSection(c *ui.Context, p *theme.Palette, sel hdsSel, rows []herdr.Conversation, showProject bool, activeTab string, now int64) {
	s := &a.hds
	blocked := false
	for _, cv := range rows {
		if cv.Pane.Agent != "" && cv.Pane.AgentStatus == herdr.StatusBlocked {
			blocked = true
		}
	}
	snap := sel.State.Snapshot
	a.hdsFoldSection(c, p, "pn", i18n.T("herdr.sidebar.pinned", "Pinned"), len(rows), blocked, &s.pinnedFolded, "alma.herdr.pinnedFolded", func() {
		ui.Column(c.Key("pn-rows")).Shrink(0).Padding(2, 0, 0, 0).Children(func() {
			for _, cv := range rows {
				cv := cv
				id := cv.Tab.ID
				space := ""
				if w := snap.FindWorkspace(cv.Tab.WorkspaceID); w != nil {
					space = w.Label
				}
				ui.Column(c.Key("row:" + id)).Shrink(0).Radius(7).Transition(hdsItem()).Children(func() {
					muted := sel.State.MutedTabs[id] || (sel.State.Muted != nil && sel.State.Muted[cv.Tab.WorkspaceID])
					a.hdsRow(c, p, sel, cv, space, showProject, id == activeTab, muted, now)
				})
			}
		})
	})
}

// hdsWithout is rows less the ones in drop.
func hdsWithout(rows, drop []herdr.Conversation) []herdr.Conversation {
	if len(drop) == 0 {
		return rows
	}
	gone := make(map[string]bool, len(drop))
	for _, cv := range drop {
		gone[cv.Tab.ID] = true
	}
	var out []herdr.Conversation
	for _, cv := range rows {
		if !gone[cv.Tab.ID] {
			out = append(out, cv)
		}
	}
	return out
}
