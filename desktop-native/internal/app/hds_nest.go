package app

// A tab's further agents (an agent that opened another in a split) are its
// lead's children: drawn indented under the lead's row and never as rows of
// their own beside the tabs. The lead and its children are one unit: they
// are pinned, sectioned, sorted by time and dragged together. A unit is in
// Needs you when any agent in it asks, in Working when any works, and its
// time is its newest agent's. A child whose lead is not in the list (unread
// only, a search) stands alone as a row of its own (X: Miaouqb5l: each sub-
// agent showed twice, once under its main chat and once beside it).

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsKidIndent puts a child's mark under its lead's title.
const hdsKidIndent = 19

// hdsUnit is a row of the list and the further agents nested under it.
type hdsUnit struct {
	Lead herdr.Conversation
	Kids []herdr.Conversation
}

// rows is the unit flat: the lead, then its children.
func (u hdsUnit) rows() []herdr.Conversation {
	return append([]herdr.Conversation{u.Lead}, u.Kids...)
}

// time is when the unit's newest agent last moved.
func (u hdsUnit) time() int64 {
	t := u.Lead.Time
	for _, k := range u.Kids {
		t = max(t, k.Time)
	}
	return t
}

// hdsIsLead reports whether cv is its tab's lead pane.
func hdsIsLead(cv herdr.Conversation) bool { return cv.RowID() == cv.Tab.ID }

// hdsUnits groups rows into units, in the order of their leads: a further
// agent goes under its tab's lead when the lead is in rows, and is a unit of
// its own where it stands otherwise.
func hdsUnits(rows []herdr.Conversation) []hdsUnit {
	led := map[string]bool{}
	for _, cv := range rows {
		if hdsIsLead(cv) {
			led[cv.Tab.ID] = true
		}
	}
	var units []hdsUnit
	at := map[string]int{}
	for _, cv := range rows {
		if hdsIsLead(cv) {
			if _, ok := at[cv.Tab.ID]; ok {
				continue // one lead a tab
			}
			at[cv.Tab.ID] = len(units)
			units = append(units, hdsUnit{Lead: cv})
		} else if !led[cv.Tab.ID] {
			units = append(units, hdsUnit{Lead: cv})
		}
	}
	for _, cv := range rows {
		if !hdsIsLead(cv) && led[cv.Tab.ID] {
			u := &units[at[cv.Tab.ID]]
			u.Kids = append(u.Kids, cv)
		}
	}
	return units
}

// hdsTabsOf is the rows of every tab one of some has a row in: the units
// of what waits on you, whole, for Needs you.
func hdsTabsOf(rows, some []herdr.Conversation) []herdr.Conversation {
	if len(some) == 0 {
		return nil
	}
	tabs := make(map[string]bool, len(some))
	for _, cv := range some {
		tabs[cv.Tab.ID] = true
	}
	var out []herdr.Conversation
	for _, cv := range rows {
		if tabs[cv.Tab.ID] {
			out = append(out, cv)
		}
	}
	return out
}

// hdsUnitRows draws a unit: its lead's row, then each child's, indented.
// dim fades the rows neither open nor hovered (Working). It gives the
// lead's row.
func (a *App) hdsUnitRows(c *ui.Context, p *theme.Palette, sel hdsSel, u hdsUnit, space string, showProject bool, activeTab string, now int64, dim bool) ui.Element {
	muted := sel.State.MutedTabs[u.Lead.Tab.ID] || (sel.State.Muted != nil && sel.State.Muted[u.Lead.Tab.WorkspaceID])
	one := func(cv herdr.Conversation) ui.Element {
		active := cv.RowID() == activeTab
		row := a.hdsRow(c, p, sel, cv, space, showProject, active, muted, now)
		if dim {
			op := float32(.55)
			if active || row.Hovered() {
				op = 1
			}
			if op = fadeValue(row, hdsDimKey{}, op, 150*time.Millisecond); op < 1 {
				row.Opacity(op)
			}
		}
		return row
	}
	lead := one(u.Lead)
	for _, k := range u.Kids {
		k := k
		ui.Column(c.Key("kid:"+k.RowID())).Shrink(0).Padding(0, 0, 0, hdsKidIndent).Transition(hdsItem()).Children(func() {
			one(k)
		})
	}
	return lead
}
