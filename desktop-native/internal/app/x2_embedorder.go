package app

import "sort"

// cmdk (1.1.1) orders the embedding picker by moving DOM nodes: with a
// search, sort() takes the items in their current DOM order, sorts them by
// score (Array.prototype.sort, stable) and appends each to its group, then
// appends the visible groups sorted by their best score from their
// registration order. Without a search it does not sort at all, so the
// nodes stay where the last search left them. Items that stop matching
// unmount, and React inserts one that matches again before its next
// mounted sibling. So equal scores keep the order the earlier searches of
// the same popover session left, not the list's own; the session ends
// when the popover closes (its content unmounts).

type x2EmbedDOM struct {
	groups []string            // the groups' DOM order (hidden ones keep their place)
	items  map[string][]string // each group's mounted items, in DOM order
}

var x2EmbedDOMs = map[*memEmbed]*x2EmbedDOM{}

// x2EmbedReset starts a popover session: the DOM is React's order again.
func x2EmbedReset(e *memEmbed) { delete(x2EmbedDOMs, e) }

// x2ReactPlace is a keyed child list after React's commit: dom without
// the keys no longer rendered (when drop), and each newly rendered key of
// react inserted before its next sibling that was already there, or
// appended.
func x2ReactPlace(dom, react []string, drop bool) []string {
	in := make(map[string]bool, len(react))
	for _, k := range react {
		in[k] = true
	}
	old := make(map[string]bool, len(dom))
	out := make([]string, 0, len(react))
	for _, k := range dom {
		if !drop || in[k] {
			out = append(out, k)
			old[k] = true
		}
	}
	for i, k := range react {
		if old[k] {
			continue
		}
		pos := len(out)
	next:
		for _, s := range react[i+1:] {
			if old[s] {
				for j, o := range out {
					if o == s {
						pos = j
						break next
					}
				}
			}
		}
		out = append(out, "")
		copy(out[pos+1:], out[pos:])
		out[pos] = k
	}
	return out
}

// x2EmbedOrder lays out the picker's groups as cmdk's DOM holds them.
// gkeys are the groups with matching items in React's order, ikeys and
// scores their matching items in React's order. It returns the groups'
// order and each group's item order, as indexes into the inputs.
func x2EmbedOrder(e *memEmbed, search string, gkeys []string, ikeys [][]string, scores [][]float64) (gorder []int, iorder [][]int) {
	d := x2EmbedDOMs[e]
	if d == nil {
		d = &x2EmbedDOM{items: map[string][]string{}}
		x2EmbedDOMs[e] = d
	}
	d.groups = x2ReactPlace(d.groups, gkeys, false)
	score := map[string]float64{}
	best := map[string]float64{}
	for i, g := range gkeys {
		d.items[g] = x2ReactPlace(d.items[g], ikeys[i], true)
		for j, k := range ikeys[i] {
			score[g+"\x00"+k] = scores[i][j]
			best[g] = max(best[g], scores[i][j])
		}
	}
	for g := range d.items {
		found := false
		for _, k := range gkeys {
			found = found || k == g
		}
		if !found {
			d.items[g] = nil // nothing of it renders
		}
	}
	if search != "" {
		for _, g := range gkeys {
			its := d.items[g]
			sort.SliceStable(its, func(i, j int) bool { return score[g+"\x00"+its[i]] > score[g+"\x00"+its[j]] })
		}
		vis := append([]string(nil), gkeys...)
		sort.SliceStable(vis, func(i, j int) bool { return best[vis[i]] > best[vis[j]] })
		shown := map[string]bool{}
		for _, g := range vis {
			shown[g] = true
		}
		groups := make([]string, 0, len(d.groups))
		for _, g := range d.groups {
			if !shown[g] {
				groups = append(groups, g)
			}
		}
		d.groups = append(groups, vis...)
	}
	gi := map[string]int{}
	for i, g := range gkeys {
		gi[g] = i
	}
	iorder = make([][]int, len(gkeys))
	for _, g := range d.groups {
		i, ok := gi[g]
		if !ok {
			continue
		}
		gorder = append(gorder, i)
		ii := map[string]int{}
		for j, k := range ikeys[i] {
			ii[k] = j
		}
		for _, k := range d.items[g] {
			iorder[i] = append(iorder[i], ii[k])
		}
	}
	return gorder, iorder
}

// x2EmbedKey is a picker row's cmdk value.
func x2EmbedKey(r memEmbedRow) string {
	if r.opt != nil {
		return r.opt.value
	}
	return "__clear__"
}

// x2EmbedGroups reorders w7EmbedRows' groups (G) of items (I), reached
// through the accessors, by x2EmbedOrder.
func x2EmbedGroups[G, I any](e *memEmbed, search string, groups []G, name func(G) string, items func(G) []I, item func(I) (string, float64), setItems func(G, []I)) []G {
	gk := make([]string, len(groups))
	ik := make([][]string, len(groups))
	sc := make([][]float64, len(groups))
	for i, g := range groups {
		gk[i] = name(g)
		for _, it := range items(g) {
			k, s := item(it)
			ik[i], sc[i] = append(ik[i], k), append(sc[i], s)
		}
	}
	gord, iord := x2EmbedOrder(e, search, gk, ik, sc)
	out := make([]G, 0, len(gord))
	for _, gi := range gord {
		g, its := groups[gi], items(groups[gi])
		next := make([]I, 0, len(its))
		for _, ii := range iord[gi] {
			next = append(next, its[ii])
		}
		setItems(g, next)
		out = append(out, g)
	}
	return out
}
