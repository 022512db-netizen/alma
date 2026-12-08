package app

// Pinned herdr chats: a conversation pinned from its context menu sits in
// a Pinned section at the top of the sidebar, in the order it was pinned,
// whatever its agent is doing; it leaves Needs you, Working, Settled and
// its workspace group while pinned (its row still shows what it is doing).
// The computer's Alma keeps the pins (GET/PUT /api/herdr/pins), so the
// desktop, the phone and every other client of it show the same ones; the
// pins this app kept itself before (alma.herdr.pinned.<host>) go up once.
// Against an older Alma they stay here. A pin whose tab herdr doesn't show
// is left out of the list, not dropped (Herdr Core restarting shows none
// for a while); archiving the chat unpins it.

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func hdsPinnedKey(host string) string { return "alma.herdr.pinned." + host }

// hdsPinStore is host's store when its Alma keeps the pins, else nil.
func (a *App) hdsPinStore(host string) (*herdr.Store, []string) {
	if a.hds.reg == nil {
		return nil, nil
	}
	st := a.hds.reg.Running(host)
	if st == nil {
		return nil, nil
	}
	pins := st.State().Pins
	if pins == nil {
		return nil, nil
	}
	return st, pins
}

// hdsLocalPins is the pins this app keeps itself for host.
func (a *App) hdsLocalPins(host string) []string {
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

func (a *App) hdsSaveLocalPins(host string, pins []string) {
	a.hdsLocalPins(host)
	a.hds.pinned[host] = pins
	artPrefSet(hdsPinnedKey(host), pins)
}

func hdsPinCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 15*time.Second)
}

// hdsPinnedTabs is host's pinned tab ids, in the order they were pinned.
func (a *App) hdsPinnedTabs(host string) []string {
	st, pins := a.hdsPinStore(host)
	if st == nil {
		return a.hdsLocalPins(host)
	}
	if s := &a.hds; !s.pinMoved[host] {
		// The pins kept here before go up once, unless the computer has
		// some already; then they are left behind.
		if s.pinMoved == nil {
			s.pinMoved = map[string]bool{}
		}
		s.pinMoved[host] = true
		if old := a.hdsLocalPins(host); len(old) > 0 && len(pins) > 0 {
			a.hdsSaveLocalPins(host, nil)
		} else if len(old) > 0 {
			// Kept here until the computer has them; tried once a run.
			go func() {
				ctx, cancel := hdsPinCtx()
				defer cancel()
				if st.SetPins(ctx, old) == nil {
					a.update(func() { a.hdsSaveLocalPins(host, nil) })
				}
			}()
		}
	}
	return pins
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
	if st, _ := a.hdsPinStore(host); st != nil {
		go func() {
			ctx, cancel := hdsPinCtx()
			defer cancel()
			if err := st.SetPinned(ctx, tab, on); err != nil {
				a.hdsFail("herdr.menu.pinFailed", "Couldn't change pinned chats: {{error}}", err)
			}
		}()
		return
	}
	var next []string
	for _, id := range a.hdsLocalPins(host) {
		if id != tab {
			next = append(next, id)
		}
	}
	if on {
		next = append(next, tab)
	}
	a.hdsSaveLocalPins(host, next)
}

// hdsUnpinArchived unpins the tab of a chat being archived. Nothing else
// drops a pin: a pin whose tab a snapshot lacks is only left out of the
// list (hdsSplitPinned). Herdr Core leaves a tab out of its snapshot until
// its terminals are back, so pruning by snapshot unpinned every chat each
// time it restarted.
func (a *App) hdsUnpinArchived(host string, snap herdr.Snapshot, paneID string) {
	pane := snap.FindPane(paneID)
	if pane == nil || pane.TabID == "" || len(snap.PanesOf(pane.TabID)) > 1 {
		return
	}
	if a.hdsIsPinned(host, pane.TabID) {
		a.hdsSetPinned(host, pane.TabID, false)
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
	// A pin is a tab: every agent in it comes along, in the tab's order,
	// and so do the tabs listed under it (a swarm's workers, hds_nest.go).
	home := hdsHomes(rows)
	slot := make([][]herdr.Conversation, len(pins))
	for i := range rows {
		j, ok := at[rows[i].Tab.ID]
		if !ok {
			j, ok = at[home(rows[i])]
		}
		if ok {
			slot[j] = append(slot[j], rows[i])
			continue
		}
		rest = append(rest, rows[i])
	}
	for _, cvs := range slot {
		pinned = append(pinned, cvs...)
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
	units := hdsUnits(rows)
	a.hdsFoldSection(c, p, "pn", i18n.T("herdr.sidebar.pinned", "Pinned"), len(units), blocked, &s.pinnedFolded, "alma.herdr.pinnedFolded", func() {
		ui.Column(c.Key("pn-rows")).Shrink(0).Padding(2, 0, 0, 0).Children(func() {
			for _, u := range units {
				u := u
				space := ""
				if w := snap.FindWorkspace(u.Lead.Tab.WorkspaceID); w != nil {
					space = w.Title()
				}
				ui.Column(c.Key("row:" + u.Lead.RowID())).Shrink(0).Radius(7).Transition(hdsItem()).Children(func() {
					a.hdsUnitRows(c, p, sel, u, space, showProject, activeTab, now, false)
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
		gone[cv.RowID()] = true
	}
	var out []herdr.Conversation
	for _, cv := range rows {
		if !gone[cv.RowID()] {
			out = append(out, cv)
		}
	}
	return out
}
