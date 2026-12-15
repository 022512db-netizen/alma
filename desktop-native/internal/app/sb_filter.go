package app

import (
	"bytes"
	"encoding/json"
	"hash/fnv"
	"sort"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A project's chats filtered from its menu (Discord: Been): the chats never
// renamed by hand, those waiting on the person (a permission or a
// question), those with a reply not yet read. Ticked together they narrow.
// The open chat stays in the list, so reading it does not pull it away.
const (
	sbFUnrenamed uint8 = 1 << iota
	sbFWaiting
	sbFUnread
)

const sbFilterKey = "alma.projectChatFilters"

// sbFilters is the filters by project id, loaded once from localStorage.
func (a *App) sbFilters() map[string]uint8 {
	s := &a.sb
	if s.projFilter == nil {
		s.projFilter = map[string]uint8{}
		if raw, ok := cvLocalGet(sbFilterKey); ok {
			var m map[string]uint8
			if json.Unmarshal([]byte(raw), &m) == nil {
				for k, v := range m {
					if v != 0 {
						s.projFilter[k] = v
					}
				}
			}
		}
	}
	return s.projFilter
}

// sbFilterToggle flips one filter of a project, or clears them all (bit 0).
func (a *App) sbFilterToggle(ws string, bit uint8) {
	m := a.sbFilters()
	f := m[ws] ^ bit
	if bit == 0 {
		f = 0
	}
	if f == 0 {
		delete(m, ws)
	} else {
		m[ws] = f
	}
	a.sb.proj.rev++
	if b, err := json.Marshal(m); err == nil {
		cvLocalSet(sbFilterKey, string(b))
	}
}

// sbTitleByUser is whether the chat's title was set by the person: the
// server marks a rename (metadata.titleByUser).
func sbTitleByUser(t *api.Thread) bool {
	return bytes.Contains(t.Metadata, []byte(`"titleByUser":true`))
}

// sbFilterMatch is whether a chat passes every filter in f.
func (a *App) sbFilterMatch(t *api.Thread, f uint8) bool {
	if f&sbFUnrenamed != 0 && sbTitleByUser(t) {
		return false
	}
	if f&sbFUnread != 0 && !a.threadUnread(t.ID) {
		return false
	}
	if f&sbFWaiting != 0 {
		if sbWaitingCounts == nil {
			return false
		}
		if ap, q := sbWaitingCounts(a, t.ID); ap+q == 0 {
			return false
		}
	}
	return true
}

// sbFilterSig changes when a filtered list would: which chats are unread,
// waiting or renamed. 0 while no project is filtered, so the list's cache
// key stays as it was.
func (a *App) sbFilterSig() uint64 {
	m := a.sbFilters()
	if len(m) == 0 {
		return 0
	}
	h := fnv.New64a()
	ids := make([]string, 0, len(a.unread))
	for id, on := range a.unread {
		if on && !a.suppressLeadChildUnread(id) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		h.Write([]byte(id))
		h.Write([]byte{0})
	}
	h.Write([]byte{1})
	for i := range a.threads {
		t := &a.threads[i]
		var b byte
		if sbTitleByUser(t) {
			b |= 1
		}
		if sbWaitingCounts != nil {
			if ap, q := sbWaitingCounts(a, t.ID); ap+q > 0 {
				b |= 2
			}
		}
		if b != 0 {
			h.Write([]byte(t.ID))
			h.Write([]byte{b})
		}
	}
	return h.Sum64() | 1
}

// sbFilterApply is a group's chats under its filter; ok is false when the
// project has none.
func (a *App) sbFilterApply(g *sbProjGroup) (shown []int, ok bool) {
	f := a.sbFilters()[g.id]
	if f == 0 {
		return nil, false
	}
	shown = []int{}
	for _, ti := range g.threads {
		t := a.sbThread(ti)
		if t.ID == a.current || a.sbFilterMatch(t, f) {
			shown = append(shown, ti)
		}
	}
	return shown, true
}

// sbFilterMenu is the filters' section of a project's menu. Ticking keeps
// the menu open, so two can be crossed.
func (a *App) sbFilterMenu(c *ui.Context, p *theme.Palette, wsID string, open bool) {
	f := a.sbFilters()[wsID]
	ui.Text(c, i18n.T("sidebar.project.filter", "Filter chats")).Padding(4.875, 6.5).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground)
	item := func(key string, icon *ui.SVG, label string, bit uint8) {
		var tr func()
		if f&bit != 0 {
			tr = func() { ui.Icon(c, luCheck).Size(13, 13).TextColor(p.Foreground).Shrink(0).MarginStart(6.5) }
		}
		if sbMenuItem(c, p, key, icon, p.MutedForeground, label, p.Foreground, tr).Clicked() && open {
			a.sbFilterToggle(wsID, bit)
		}
	}
	item("f-unrenamed", sbIPencil, i18n.T("sidebar.project.filterUnrenamed", "Not renamed"), sbFUnrenamed)
	item("f-waiting", sbIClock, i18n.T("sidebar.project.filterWaiting", "Waiting for me"), sbFWaiting)
	item("f-unread", luMailDot, i18n.T("sidebar.project.filterUnread", "Unread replies"), sbFUnread)
	if f != 0 {
		if sbMenuItem(c, p, "f-clear", nil, p.MutedForeground, i18n.T("sidebar.project.filterClear", "Show all chats"), p.MutedForeground, nil).Clicked() && open {
			a.sbFilterToggle(wsID, 0)
			a.sb.wsMenu = nil
		}
	}
}
