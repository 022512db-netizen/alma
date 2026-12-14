package app

// Search in the herdr chat list. On the agents side the sidebar's Search
// button opens a field under the header instead of Alma's palette, which
// knows only Alma's own chats; the list narrows to the chats whose title,
// latest task, workspace, agent or folder hold every word typed, pinned
// and waiting ones too, in one list without sections. Esc empties the
// field, and closes it once empty; the × closes it.

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsFold is s lowercased, its accents dropped: "Café" finds "cafe".
func hdsFold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	if out, _, err := transform.String(t, s); err == nil {
		s = out
	}
	return strings.ToLower(s)
}

// hdsSearchMatch says whether every word of query is somewhere in hay.
func hdsSearchMatch(query string, hay ...string) bool {
	words := strings.Fields(hdsFold(query))
	if len(words) == 0 {
		return true
	}
	h := hdsFold(strings.Join(hay, "\n"))
	for _, w := range words {
		if !strings.Contains(h, w) {
			return false
		}
	}
	return true
}

// hdsConvHay is what a chat is found by.
func hdsConvHay(snap herdr.Snapshot, cv herdr.Conversation) []string {
	hay := []string{cv.Title, herdr.LatestTask(cv.Pane, cv.Title), herdr.PaneAgentLabel(cv.Pane), cv.Pane.Cwd, cv.Pane.SessionAgent, cv.Pane.Agent}
	if ws := snap.FindWorkspace(cv.Tab.WorkspaceID); ws != nil {
		hay = append(hay, ws.Label, ws.Machine)
	}
	return hay
}

// hdsSearching is the query while the field is open, "" otherwise.
func (a *App) hdsSearching() string {
	if !a.hds.searchOpen {
		return ""
	}
	return strings.TrimSpace(a.hds.search)
}

func (a *App) hdsOpenSearch() {
	s := &a.hds
	a.sidebarShown = true
	s.searchOpen, s.searchFocus = true, true
}

func (a *App) hdsCloseSearch() {
	s := &a.hds
	s.searchOpen, s.search = false, ""
}

// hdsSearchField is the field under the header.
func (a *App) hdsSearchField(c *ui.Context, p *theme.Palette) {
	s := &a.hds
	if !s.searchOpen {
		return
	}
	t := hdsItem()
	t.Enter, t.Exit = &ui.Motion{Collapse: true}, &ui.Motion{Collapse: true}
	ui.Row(c.Key("hds-search")).Shrink(0).Height(28).Margin(0, 8, 6, 8).Padding(0, 4, 0, 8).Gap(6).Radius(7).AlignItems(ui.Center).
		Background(p.Foreground.Alpha(0.05)).Transition(t).Children(func() {
		ui.Icon(c, luSearch).Size(12, 12).Shrink(0).TextColor(p.MutedForeground)
		in := ui.TextInputBase(c.Key("hds-search-in"), &s.search).PlainSelection().
			Placeholder(i18n.T("herdr.sidebar.searchChats", "Search chats")).PlaceholderColor(p.MutedForeground).
			TextColor(p.Foreground).FontSize(textSm).LineHeight(lhSm).Grow(1).MinWidth(0).Height(26).Padding(0).
			Background(ui.Transparent).BorderWidth(0).Label(i18n.T("herdr.sidebar.searchChats", "Search chats"))
		if s.searchFocus {
			in.Focus()
			s.searchFocus = false
		}
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 || k.Key != ui.KeyEscape {
				return false
			}
			if s.search != "" {
				s.search = ""
			} else {
				a.hdsCloseSearch()
			}
			return true
		})
		x := ui.ButtonBase(c.Key("hds-search-x")).Size(20, 20).Shrink(0).Radius(5).Justify(ui.Center).AlignItems(ui.Center).
			Label(i18n.T("common.close", "Close"))
		if x.Hovered() {
			x.Background(p.Foreground.Alpha(0.06))
		}
		x.Transition(colorFade(hoverDuration))
		x.Children(func() {
			ui.Icon(c, hdsIX).Size(12, 12).TextColor(p.Foreground.Alpha(0.5))
		})
		if x.Clicked() {
			a.hdsCloseSearch()
		}
	})
}

// hdsFound is the list while searching: every chat in scope that matches,
// pinned first, in one run of rows.
func (a *App) hdsFound(c *ui.Context, p *theme.Palette, sel hdsSel, q string, pinned, list []herdr.Conversation, showProject bool, activeTab string, now int64) {
	snap := sel.State.Snapshot
	var found []herdr.Conversation
	scope := append(append([]herdr.Conversation{}, pinned...), list...)
	for _, cv := range scope {
		if hdsSearchMatch(q, hdsConvHay(snap, cv)...) {
			found = append(found, cv)
		}
	}
	// Then what the chats said, once the computer has answered.
	cq := strings.TrimSpace(q)
	found, snips := hdsWithHits(snap, scope, found, a.hdsContentHits(sel, cq))
	found = hdsWithLeads(scope, found) // a swarm's worker under its coordinator
	if len(found) == 0 {
		if a.hdsContentSearching(sel, cq) {
			hdsPlaceholder(c, p, i18n.T("herdr.sidebar.searching", "Searching…"), "", true, nil)
			return
		}
		hdsPlaceholder(c, p, i18n.T("herdr.sidebar.noMatches", "No matching chats"), "", false, nil)
		return
	}
	ui.Column(c.Key("hds-found")).Shrink(0).Padding(4, 0, 0, 0).Children(func() {
		// A further agent found with its lead sits under it (hds_nest.go).
		units := hdsUnits(found)
		for _, u := range units {
			rows := u.rows()
			var lead ui.Element
			for i, cv := range rows {
				cv := cv
				id := cv.RowID()
				el := ui.Column(c.Key("found:" + id)).Shrink(0).Radius(7).Transition(hdsItem())
				if i > 0 {
					el.Padding(0, 0, 0, hdsKidIndent)
				}
				el.Children(func() {
					if i > 0 {
						above := float32(0)
						if i == 1 {
							above = hdsLinkAbove(lead)
						}
						hdsKidLink(c, p, above, i == len(rows)-1)
					}
					muted := sel.State.MutedTabs[cv.Tab.ID] || (sel.State.Muted != nil && sel.State.Muted[cv.Tab.WorkspaceID])
					label := ""
					if ws := snap.FindWorkspace(cv.Tab.WorkspaceID); ws != nil {
						label = ws.Title()
					}
					if sn, ok := snips[id]; ok {
						a.hds.snip = hdsSnip{text: sn, q: cq}
					}
					row := a.hdsRow(c, p, sel, cv, label, showProject, id == activeTab, muted, now)
					if i == 0 {
						lead = row
					}
					a.hds.snip = hdsSnip{}
				})
			}
		}
	})
}
