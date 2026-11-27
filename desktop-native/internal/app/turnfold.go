package app

// One click folds or opens every tool call and every thinking block of a
// turn (Discord: lxcontract). The button sits in the turn's toolbar, after
// Worked for, once the turn has two or more of them: when anything of the
// turn is open it folds it all, else it opens it all — each activity rail
// as the timeline, every tool row's detail, and a reasoning-with-images
// block. It only sets each item's state; their own toggles work as before.
// The regions snap rather than ease, so that a dozen of them don't slide at
// once, and the toolbar keeps its place on screen as the turn above it
// grows or shrinks.

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var (
	tfChevronsDownUp = lucide(`<path d="m7 20 5-5 5 5"></path><path d="m7 4 5 5 5-5"></path>`)
	tfChevronsUpDown = lucide(`<path d="m7 15 5 5 5-5"></path><path d="m7 9 5-5 5 5"></path>`)
)

// tfSnapFor is how long after a bulk toggle the turn's regions snap.
const tfSnapFor = 150 * time.Millisecond

// turnFold is what of a turn folds: its activity segments with their tool
// rows, and its reasoning-with-images blocks.
type turnFold struct {
	segs    []turnFoldSeg
	reasons []string // w5 reasoning block keys
	units   int      // tool calls and thinking blocks
}

type turnFoldSeg struct {
	key  string
	rows []string
}

// turnFoldOf lists the turn's foldable blocks, keyed as msgActivity,
// msgPhaseBody and w5Reasoning key their state.
func turnFoldOf(m *api.Message, d *msgDerived) turnFold {
	var f turnFold
	for gi := range d.groups {
		g := &d.groups[gi]
		switch g.kind {
		case msgGroupActivity:
			seg := turnFoldSeg{key: fmt.Sprintf("%s-activity-%d", m.ID, g.start)}
			for _, ph := range g.phases {
				if ph.kind == "thinking" {
					f.units++
					continue
				}
				for _, i := range ph.items {
					if m.Message.Parts[i].IsTool() {
						f.units++
						seg.rows = append(seg.rows, fmt.Sprintf("%s-row-%d", seg.key, i))
					}
				}
			}
			f.segs = append(f.segs, seg)
		case w5GroupReasoning:
			f.units++
			f.reasons = append(f.reasons, m.ID+":"+itoa(g.start))
		}
	}
	return f
}

// turnFoldFor is turnFoldOf, kept on the derived parts while they hold.
func turnFoldFor(m *api.Message, d *msgDerived) *turnFold {
	if d.fold == nil {
		f := turnFoldOf(m, d)
		d.fold = &f
	}
	return d.fold
}

// turnFoldAnyOpen is whether any of the turn's blocks shows open: a rail
// (the timeline or one phase), or a reasoning block. A row's detail inside
// a folded rail doesn't show, so it doesn't count.
func (a *App) turnFoldAnyOpen(f turnFold) bool {
	s := a.msgState()
	for _, seg := range f.segs {
		if st := s.segs[seg.key]; st != nil && (st.timeline || st.selected >= 0) {
			return true
		}
	}
	for _, k := range f.reasons {
		if b := a.w5().reason.blocks[k]; b != nil && b.open {
			return true
		}
	}
	return false
}

// turnFoldSet opens or folds every block of the turn.
func (a *App) turnFoldSet(m *api.Message, f turnFold, open bool, now time.Time) {
	s := a.msgState()
	for _, seg := range f.segs {
		st := s.segs[seg.key]
		if st == nil {
			st = &msgSegState{selected: -1, hoverPhase: -1}
			s.segs[seg.key] = st
		}
		st.timeline, st.selected = open, -1
		for _, r := range seg.rows {
			s.rows[r] = open
		}
	}
	rs := &a.w5().reason
	if rs.blocks == nil {
		rs.blocks = map[string]*w5ReasonBlock{}
	}
	for _, k := range f.reasons {
		b := rs.blocks[k]
		if b == nil {
			b = &w5ReasonBlock{}
			rs.blocks[k] = b
		}
		b.open, b.closeAt = open, time.Time{}
	}
	s.foldSnap, s.foldSnapUntil = m.ID+"-activity-", now.Add(tfSnapFor)
}

// turnFoldSnaps is whether the collapse region key belongs to a turn just
// folded or opened at once, so it takes its end state without easing.
func (a *App) turnFoldSnaps(c *ui.Context, key string) bool {
	s := a.msgState()
	if s.foldSnap == "" {
		return false
	}
	if !c.Now().Before(s.foldSnapUntil) {
		s.foldSnap = ""
		return false
	}
	return len(key) >= len(s.foldSnap) && key[:len(s.foldSnap)] == s.foldSnap
}

// turnFoldKey is the toolbar's scroll-anchor key (w5ActRoot).
func turnFoldKey(m *api.Message) string { return m.ID + "-fold" }

// turnFoldButton is the toolbar's fold-all / open-all button, nothing when
// the turn has fewer than two blocks.
func (a *App) turnFoldButton(c *ui.Context, p *theme.Palette, m *api.Message, d *msgDerived, btn ghostIcon) {
	f := turnFoldFor(m, d)
	if f.units < 2 {
		return
	}
	open := a.turnFoldAnyOpen(*f)
	icon, label := tfChevronsUpDown, i18n.T("activity.expandAll", "Expand all")
	if open {
		icon, label = tfChevronsDownUp, i18n.T("activity.collapseAll", "Collapse all")
	}
	if btn.build(c, p, icon, label).Clicked() {
		a.w5ActAnchorStart(c, turnFoldKey(m)) // keep the toolbar where it is
		a.turnFoldSet(m, *f, !open, c.Now())
	}
}
