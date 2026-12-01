package app

import (
	"strings"
)

// w7: keyboard behaviour of the Tool/Vision model selector and the
// embedding model combobox.

// w7PickSeen is what ToolModelSelector's effects saw last frame: a search
// change resets the highlight (useEffect [search]) and a highlight change
// scrolls its row into view (virtualizer.scrollToIndex, align 'auto').
type w7PickSeen struct {
	search string
	hi     int
}

var w7PickSeens = map[*modelPick]*w7PickSeen{}

// w7PickTrack runs before the highlight is clamped; true when the
// highlighted row should be revealed this frame.
func w7PickTrack(st *modelPick) bool {
	t := w7PickSeens[st]
	if t == nil {
		t = &w7PickSeen{search: st.search, hi: st.hi}
		w7PickSeens[st] = t
	}
	reveal := false
	if t.search != st.search {
		t.search, st.hi, reveal = st.search, 0, true
	}
	if t.hi != st.hi {
		reveal = true
	}
	t.hi = st.hi
	return reveal
}

// ---- EmbeddingModelSelector (cmdk) ----

// w7EmbedSeen is cmdk's selection bookkeeping: a search change selects
// the first item and scrolls to it, arrow keys scroll the selection into
// view (block 'nearest'); pointer hover selects without scrolling.
type w7EmbedSeen struct {
	search string
	nav    bool
}

var w7EmbedSeens = map[*memEmbed]*w7EmbedSeen{}

func w7EmbedSeenOf(e *memEmbed) *w7EmbedSeen {
	t := w7EmbedSeens[e]
	if t == nil {
		t = &w7EmbedSeen{search: e.search}
		w7EmbedSeens[e] = t
	}
	return t
}

// w7EmbedNav marks an arrow-key move of the selection.
func w7EmbedNav(e *memEmbed) { w7EmbedSeenOf(e).nav = true }

// w7EmbedRows builds the combobox's rows as cmdk filters and sorts them:
// each item scores commandScore(value + " " + keywords) against the raw
// search, a 0 hides it, and with a search the items sort by score
// (stable) inside their groups and the groups by their best item. It
// also resets the selection on a search change, and reports whether the
// selected row should scroll into view.
func (a *App) w7EmbedRows(e *memEmbed, opts []memEmbedOpt, value, eff string, selected *memEmbedOpt) (rows []memEmbedRow, selectable []int, reveal bool) {
	t := w7EmbedSeenOf(e)
	if t.search != e.search {
		t.search, e.hi, reveal = e.search, 0, true
	}
	if t.nav {
		t.nav, reveal = false, true
	}
	search := e.search
	score := func(v string, keywords ...string) float64 {
		if search == "" {
			return 1
		}
		var kw []string
		for _, k := range keywords {
			if k != "" {
				kw = append(kw, k)
			}
		}
		if len(kw) > 0 {
			v += " " + strings.Join(kw, " ")
		}
		return uiSCommandScore(strings.TrimSpace(v), search)
	}
	type item struct {
		row   memEmbedRow
		score float64
	}
	type group struct {
		header memEmbedRow
		items  []item
		best   float64
	}
	// Groups as the component renders them: the clear item, local models
	// first, then the selected provider, the selected model first in its
	// group.
	var order []string
	byName := map[string][]memEmbedOpt{}
	isLocal := map[string]bool{}
	for _, o := range opts {
		if _, ok := byName[o.providerName]; !ok {
			order = append(order, o.providerName)
		}
		byName[o.providerName] = append(byName[o.providerName], o)
		if o.providerID == "__local__" {
			isLocal[o.providerName] = true
		}
	}
	front := func(name string) {
		for i, n := range order {
			if n == name && i > 0 {
				order = append([]string{n}, append(order[:i:i], order[i+1:]...)...)
				return
			}
		}
	}
	if selected != nil {
		front(selected.providerName)
	}
	for n := range isLocal {
		front(n)
	}
	var groups []*group
	if value != "" {
		if s := score("__clear__"); s > 0 {
			groups = append(groups, &group{items: []item{{memEmbedRow{clear: true}, s}}, best: s})
		}
	}
	for _, n := range order {
		g := byName[n]
		for i := range g {
			if g[i].value == eff && i > 0 {
				o := g[i]
				g = append([]memEmbedOpt{o}, append(g[:i:i], g[i+1:]...)...)
				break
			}
		}
		gr := &group{header: memEmbedRow{header: n, local: isLocal[n]}}
		for i := range g {
			o := g[i]
			s := score(o.value, o.modelID, o.name, o.providerName)
			if s <= 0 {
				continue
			}
			gr.items = append(gr.items, item{memEmbedRow{opt: &o, local: isLocal[n]}, s})
			gr.best = max(gr.best, s)
		}
		if len(gr.items) > 0 {
			groups = append(groups, gr)
		}
	}
	// The search sorts them as cmdk moves its nodes (stable from their
	// order in the DOM).
	groups = x2EmbedGroups(e, search, groups, func(g *group) string { return g.header.header }, func(g *group) []item { return g.items }, // x2_embedorder.go: cmdk's DOM order
		func(it item) (string, float64) { return x2EmbedKey(it.row), it.score }, func(g *group, its []item) { g.items = its })
	for _, g := range groups {
		if g.header.header != "" {
			rows = append(rows, g.header)
		}
		for _, it := range g.items {
			selectable = append(selectable, len(rows))
			rows = append(rows, it.row)
		}
	}
	if e.hi >= len(selectable) {
		e.hi = max(len(selectable)-1, 0)
	}
	return rows, selectable, reveal
}

// w7EmbedGroupLogo is the ProviderLogo a non-local group heading shows.
func (e *memEmbed) w7EmbedGroupLogo(name string) (ptype, icon string) {
	for _, pr := range e.providers {
		if pr.Name == name {
			return pr.Type, pr.Icon
		}
	}
	return "", ""
}

// w7EmbedProvIcon is the selected option's provider icon.
func (e *memEmbed) w7EmbedProvIcon(providerID string) string {
	for _, pr := range e.providers {
		if pr.ID == providerID {
			return provIconFor(pr.ID, pr.Icon, pr.BaseURL)
		}
	}
	return ""
}
