package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The project sidebar's status group: over the projects, the chats that
// need you (a tool approval or a question waits) and the ones still
// running, so what is happening reads before what exists. Only other
// chats are listed: the open one shows its own state in the chat, and a
// send there must not shift the list. Empty, the group is not drawn.

type sbStatusRow struct {
	t     api.Thread // a copy: the rows outlive a.threads while the group glides shut
	needs bool
}

type sbStatusHKey struct{}

// sbStatusRows is the group's rows, needs-you first, each part in the
// sidebar's order.
func (a *App) sbStatusRows() []sbStatusRow {
	needs := map[string]bool{}
	if s := a.msgPend; s != nil {
		for _, r := range s.approvals {
			if r.ThreadID != "" {
				needs[r.ThreadID] = true
			}
		}
		for _, q := range s.questions {
			if q.ThreadID != "" {
				needs[q.ThreadID] = true
			}
		}
	}
	if len(needs) == 0 && len(a.generating) == 0 {
		return nil
	}
	var n, r []sbStatusRow
	for i := range a.threads {
		t := &a.threads[i]
		if t.ID == a.current || t.ID == a.sb.pers.id { // Alma's own card shows its spinner
			continue
		}
		switch {
		case needs[t.ID]:
			n = append(n, sbStatusRow{*t, true})
		case a.generating[t.ID]:
			r = append(r, sbStatusRow{*t, false})
		}
	}
	return append(n, r...)
}

// sbStatusSection draws the group; it glides open and shut on its
// measured height as Pinned does, so the projects under it never jump.
func (a *App) sbStatusSection(c *ui.Context, p *theme.Palette) {
	if w3On() {
		return
	}
	s := &a.sb.proj
	live := a.sbStatusRows()
	rows := live
	if len(live) > 0 {
		s.statusLast = live
	} else {
		rows = s.statusLast // still drawn while the group glides shut
	}
	if len(rows) == 0 {
		return
	}
	target := s.statusH
	if len(live) == 0 {
		target = 0
	}
	wrap := ui.Box(c.Key("sbStatus")).Clip().Shrink(0)
	h := wrap.AnimateWith(sbStatusHKey{}, target, sbPinChevDur, twEaseOut)
	if s.statusH > 0 {
		wrap.Height(h)
	}
	if len(live) == 0 && h < 0.5 {
		s.statusLast = nil
	}
	wrap.Children(func() {
		inner := ui.Column(c.Key("sbStatusInner")).Shrink(0).Padding(0, 0, 6, 0)
		inner.Children(func() {
			section := func(needs bool, title string) {
				first := true
				for _, r := range rows {
					if r.needs != needs {
						continue
					}
					if first {
						hdr := ui.Row(c.Key("hdr" + title)).Height(22).PaddingX(8).AlignItems(ui.Center)
						if !needs && len(rows) > 0 && rows[0].needs {
							hdr.Height(28).Padding(6, 8, 0, 8) // Running under Needs you: a breath between the two
						}
						hdr.Children(func() {
							sbSectionTitle(c, p, title)
						})
						first = false
					}
					a.sbStatusRow(c, p, r)
				}
			}
			section(true, i18n.T("sidebar.status.needsYou", "Needs you"))
			section(false, i18n.T("sidebar.status.running", "Running"))
		})
		if b := inner.LayoutBounds(); b.H > 0 {
			s.statusH = b.H
		}
	})
}

// sbStatusRow is one chat of the group: its state, title and project, as
// a pinned row is drawn.
func (a *App) sbStatusRow(c *ui.Context, p *theme.Palette, r sbStatusRow) {
	t := &r.t
	id := t.ID
	row := ui.ButtonBase(c.Key("st" + id)).Height(mgNavSubH).Radius(mgNavSubRadius).PaddingX(8).Gap(8).AlignItems(ui.Center).Label(sbTitle(t))
	hovered := row.Hovered()
	if hovered {
		row.Background(sbHoverFill(p).Alpha(0.6))
	}
	row.Transition(colorFade(rowDuration))
	fg := mgCtlFg(p)
	if hovered {
		fg = p.Foreground
	}
	fg = fadeColor(row, fgKey{}, fg, hoverDuration)
	row.Children(func() {
		ui.Box(c).Size(12, 12).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			if r.needs {
				dot := sbAmber
				if p.Dark {
					dot = ui.Hex("#d3bf95")
				}
				ui.Box(c).Size(6, 6).Radius(3).Background(dot)
			} else {
				p3ClockSpinner(c).FontSize(textXs).LineHeight(lhXs)
			}
		})
		a.gwcRedact(ui.Text(c, sbTitle(t)).Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.Start).MaxLines(1).Ellipsis("…").FontSize(sbProjTitleFs).LineHeight(1.3).
			TextColor(fg), fg, gwcBar)
		a.gwcRedact(ui.Text(c, a.sbWsDisplayName(t.WorkspaceID)).MaxLines(1).Ellipsis("…").Shrink(2).MinWidth(0).MaxWidth(90).
			FontSize(mgTextLabel).LineHeight(1.43).TextColor(p.MutedForeground), p.MutedForeground, gwcBar)
	})
	if row.Clicked() {
		a.ux21OpenRow(id)
	}
	if row.RightClicked() {
		b := row.Bounds()
		x, y, _ := row.PointerPosition()
		a.sbOpenMenu(id, b.X+x, b.Y+y)
	}
}
