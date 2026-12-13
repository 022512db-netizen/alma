package app

// A tab's further agents (an agent that opened another in a split), and
// the tabs of a swarm's workers (Under: the coordinator's tab), are their
// lead's children: drawn indented under the lead's row and never as rows of
// their own beside it. The lead and its children are one unit: they are
// pinned, sectioned, sorted by time and dragged together. A unit is in
// Needs you when any agent in it asks, in Working when any works, and its
// time is its newest agent's. A child whose lead is not in the list (unread
// only, a search, a swarm whose coordinator closed) stands alone as a row
// of its own (X: Miaouqb5l: each sub-agent showed twice, once under its
// main chat and once beside it).

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsKidIndent puts a child's mark under its lead's title.
const hdsKidIndent = 19

// A hairline ties each child to its lead, so the indent reads as nesting
// and not as a row out of line: it drops from under the lead's mark and
// bends into the child's (├ for a child with more below it, └ for the
// last).
const (
	hdsLinkX    = 8 + 11/2  // the lead's mark's middle: the row's padding, half the mark
	hdsLinkMark = 15 + 11/2 // how far below a row's top its mark ends
	hdsLinkGap  = 3         // the room left either side of a mark
)

// hdsKidLink draws a child's piece of the line, inside its indented
// wrapper. above is how far it reaches up past the wrapper's top: under
// the first child, to just below the lead's mark; under the rest, none (the
// one above carried it down).
func hdsKidLink(c *ui.Context, p *theme.Palette, above float32, last bool) {
	ink := p.Foreground.Alpha(0.16)
	mid := w3Num(mgRowH, 32) / 2 // the child's mark's middle
	w := float32(hdsKidIndent + 8 - hdsLinkX - hdsLinkGap)
	if last { // └: down from above and round into the mark
		ui.Box(c.Key("link")).Absolute().Left(hdsLinkX).Top(-above).Height(above+mid+.5).Width(w).
			BorderWidth(0, 0, 1, 1).BorderColor(ink).Radius(0, 0, 0, 6).PassThrough()
		return
	}
	// ├: the trunk runs straight on to the next child, a branch off it to
	// this one (one line each, so no stretch of it is drawn twice, darker).
	ui.Box(c.Key("link-on")).Absolute().Left(hdsLinkX).Top(-above).Bottom(0).Width(1).Background(ink).PassThrough()
	ui.Box(c.Key("link")).Absolute().Left(hdsLinkX + 1).Top(mid - .5).Height(1).Width(w - 1).Background(ink).PassThrough()
}

// hdsLinkAbove is how far the first child's line reaches up into its
// lead's row: from the row's bottom to just under its mark.
func hdsLinkAbove(lead ui.Element) float32 {
	h := float32(0)
	if lead.Valid() {
		h = lead.LayoutBounds().H // last frame's
	}
	if h <= 0 {
		h = w3Num(mgRowH, 32)
	}
	return max(0, h-hdsLinkMark-hdsLinkGap)
}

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

// hdsHomes is the tab each row of rows is listed under: the tab it is
// Under (followed up, a worker's coordinator's) while that tab's lead is
// in rows, else its own.
func hdsHomes(rows []herdr.Conversation) func(herdr.Conversation) string {
	led := map[string]bool{}
	under := map[string]string{}
	for _, cv := range rows {
		if hdsIsLead(cv) {
			led[cv.Tab.ID] = true
		}
		if cv.Under != "" && cv.Under != cv.Tab.ID {
			under[cv.Tab.ID] = cv.Under
		}
	}
	return func(cv herdr.Conversation) string {
		t := cv.Tab.ID
		for range 8 { // a coordinator that is another swarm's worker; no loops
			u := under[t]
			if u == "" || !led[u] {
				break
			}
			t = u
		}
		return t
	}
}

// hdsUnits groups rows into units, in the order of their leads: a row goes
// under the lead of the tab it is listed under (hdsHomes) when that lead is
// in rows, and is a unit of its own where it stands otherwise.
func hdsUnits(rows []herdr.Conversation) []hdsUnit {
	home := hdsHomes(rows)
	led := map[string]bool{}
	for _, cv := range rows {
		if hdsIsLead(cv) && home(cv) == cv.Tab.ID {
			led[cv.Tab.ID] = true
		}
	}
	var units []hdsUnit
	at := map[string]int{}
	placed := make([]bool, len(rows))
	for i, cv := range rows {
		h := home(cv)
		switch {
		case hdsIsLead(cv) && h == cv.Tab.ID:
			placed[i] = true
			if _, ok := at[h]; ok {
				continue // one lead a tab
			}
			at[h] = len(units)
			units = append(units, hdsUnit{Lead: cv})
		case !led[h]:
			placed[i] = true
			units = append(units, hdsUnit{Lead: cv})
		}
	}
	for i, cv := range rows {
		if placed[i] {
			continue
		}
		if j, ok := at[home(cv)]; ok {
			units[j].Kids = append(units[j].Kids, cv)
		} else {
			units = append(units, hdsUnit{Lead: cv}) // never: a loop of Unders
		}
	}
	return units
}

// hdsTabsOf is the rows of every unit one of some is in: the units of what
// waits on you, whole, for Needs you.
func hdsTabsOf(rows, some []herdr.Conversation) []herdr.Conversation {
	if len(some) == 0 {
		return nil
	}
	home := hdsHomes(rows)
	homes := make(map[string]bool, len(some))
	for _, cv := range some {
		homes[home(cv)] = true
	}
	var out []herdr.Conversation
	for _, cv := range rows {
		if homes[home(cv)] {
			out = append(out, cv)
		}
	}
	return out
}

// hdsWithLeads is found with the lead of each found row listed under another
// tab's (a swarm's worker: its coordinator) put in before it, so a search
// that finds a worker shows it under its coordinator.
func hdsWithLeads(scope, found []herdr.Conversation) []herdr.Conversation {
	home := hdsHomes(scope)
	in := map[string]bool{}
	for _, cv := range found {
		in[cv.RowID()] = true
	}
	lead := map[string]herdr.Conversation{}
	for _, cv := range scope {
		if hdsIsLead(cv) {
			if _, ok := lead[cv.Tab.ID]; !ok {
				lead[cv.Tab.ID] = cv
			}
		}
	}
	var out []herdr.Conversation
	for _, cv := range found {
		if h := home(cv); h != cv.Tab.ID {
			if l, ok := lead[h]; ok && !in[l.RowID()] {
				in[l.RowID()] = true
				out = append(out, l)
			}
		}
		out = append(out, cv)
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
	for i, k := range u.Kids {
		k := k
		above := float32(0)
		if i == 0 {
			above = hdsLinkAbove(lead)
		}
		last := i == len(u.Kids)-1
		ui.Column(c.Key("kid:"+k.RowID())).Shrink(0).Padding(0, 0, 0, hdsKidIndent).Transition(hdsItem()).Children(func() {
			hdsKidLink(c, p, above, last)
			one(k)
		})
	}
	return lead
}
