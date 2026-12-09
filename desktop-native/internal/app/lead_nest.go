package app

// The sidebar files a lead's Alma threads under the lead's row, indented,
// and the lead's row folds them (Discord: Han_tiv): side by side with the
// lead, its threads read as unrelated chats.

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// leadNestMax is how deep leads of leads nest.
const leadNestMax = 3

type leadNest struct {
	ver    int
	built  bool
	parent map[string]string // a thread's id → its lead's thread id
	folded map[string]bool   // leads the person folded (true) or opened (false); the rest follow leadFoldDefault

	// The list drawn now.
	depth map[string]int // a row's depth
	kids  map[string]int // a lead's threads in the list (shown or folded)
}

// leadNestParents maps each Alma thread of an Alma lead to the lead, from
// the list of leads and the links of the leads open (they come sooner).
func (a *App) leadNestParents(h *leadHub) map[string]string {
	n := &h.nest
	if n.built && n.ver == h.allVer {
		return n.parent
	}
	n.built, n.ver = true, h.allVer
	n.parent = map[string]string{}
	set := func(lid, cid string) {
		if cid == lid {
			return
		}
		for up, k := lid, 0; up != "" && k <= leadNestMax; up, k = n.parent[up], k+1 {
			if up == cid { // a loop
				return
			}
		}
		n.parent[cid] = lid
	}
	for ref, s := range h.all {
		lid, ok := strings.CutPrefix(ref, "alma:")
		if !ok {
			continue
		}
		for _, cr := range s.Children {
			if cid, ok := strings.CutPrefix(cr, "alma:"); ok {
				set(lid, cid)
			}
		}
	}
	for ref, r := range h.refs {
		lid, ok := strings.CutPrefix(ref, "alma:")
		if !ok || r.links == nil || r.links.Lead == nil {
			continue
		}
		for _, ch := range r.links.Children {
			cid, ok := strings.CutPrefix(ch.Ref, "alma:")
			switch {
			case !ok:
			case ch.Archived:
				if n.parent[cid] == lid {
					delete(n.parent, cid)
				}
			default:
				set(lid, cid)
			}
		}
	}
	return n.parent
}

// leadNestRows puts each lead's threads in rows right under the lead, in
// their own order; a folded lead's are left out but for the open one. A
// thread whose lead is not in rows stays where it is.
func (a *App) leadNestRows(rows []int) []int {
	h := a.leadHub()
	n := &h.nest
	clear(n.depth)
	clear(n.kids)
	parent := a.leadNestParents(h)
	if len(parent) == 0 || len(rows) == 0 {
		return rows
	}
	if n.depth == nil {
		n.depth, n.kids = map[string]int{}, map[string]int{}
	}
	shown := make(map[string]bool, len(rows))
	for _, ri := range rows {
		if ri < len(a.threads) {
			shown[a.threads[ri].ID] = true
		}
	}
	var kidsOf map[string][]int
	top := make([]int, 0, len(rows))
	for _, ri := range rows {
		if ri < len(a.threads) {
			if lid := parent[a.threads[ri].ID]; lid != "" && shown[lid] {
				if kidsOf == nil {
					kidsOf = map[string][]int{}
				}
				kidsOf[lid] = append(kidsOf[lid], ri)
				continue
			}
		}
		top = append(top, ri)
	}
	if kidsOf == nil {
		return rows
	}
	out := make([]int, 0, len(rows))
	var emit func(ri, d int)
	emit = func(ri, d int) {
		out = append(out, ri)
		if ri >= len(a.threads) {
			return
		}
		id := a.threads[ri].ID
		if d > 0 {
			n.depth[id] = d
		}
		ks := kidsOf[id]
		if len(ks) == 0 || d >= leadNestMax {
			return
		}
		n.kids[id] = len(ks)
		fold := a.leadFolded(id)
		for _, k := range ks {
			if !fold || a.threads[k].ID == a.current {
				emit(k, d+1)
			}
		}
	}
	for _, ri := range top {
		emit(ri, 0)
	}
	return out
}

// leadFoldPath is Settings → User Interface → Advanced → "Fold a lead's
// chats under it", default off: on, a lead's threads start folded under
// its row until its chevron opens them, for someone who only follows the
// main chat (Discord: Miracle-).
const leadFoldPath = "ui.foldLeadThreads"

// leadFolded is whether a lead's threads are folded: the person's own
// choice on its chevron, else the setting.
func (a *App) leadFolded(id string) bool {
	if f, ok := a.leadHub().nest.folded[id]; ok {
		return f
	}
	return truthy(a.settingAt(leadFoldPath))
}

// leadNestDepth is a sidebar row's depth under its lead.
func (a *App) leadNestDepth(id string) int { return a.leadHub().nest.depth[id] }

// leadNestIndent is how far a row of depth d sits in: its title lines up
// with its lead's, past the lead's chevron.
func leadNestIndent(d int, gap float32) float32 { return float32(d) * (12 + gap) }

// leadNestChevron is the fold on a lead's row, before its title; it
// reports a click. Rows of leads without threads in the list draw none.
func (a *App) leadNestChevron(c *ui.Context, p *theme.Palette, id string, fg ui.Color) bool {
	n := &a.leadHub().nest
	if n.kids[id] == 0 {
		return false
	}
	open := !a.leadFolded(id)
	tip := i18n.T("lead.hideThreads", "Hide its threads")
	if !open {
		tip = i18n.T("lead.showThreads", "Show its threads")
	}
	b := ui.ButtonBase(c.Key("lead-fold")).Size(12, 16).Radius(radiusSm).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Label(tip).Tooltip(tip)
	col := fg.Alpha(.55)
	if b.Hovered() {
		col = fg
	}
	col = fadeColor(b, fgKey{}, col, hoverDuration)
	b.Children(func() {
		ic := ui.Icon(c.Key("chev"), leadIcChevronR).Size(12, 12).TextColor(col)
		ic.Rotate(ic.AnimateWith(leadChevKey{}, 90*boolf(open), 180*time.Millisecond, ui.CubicBezier(.77, 0, .175, 1)))
	})
	if !b.Clicked() {
		return false
	}
	if n.folded == nil {
		n.folded = map[string]bool{}
	}
	n.folded[id] = open
	return true
}
