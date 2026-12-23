package app

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The project sidebar's status group: over the projects, the chats that
// need you (a tool approval or a question waits), the ones still running
// and the latest replies not read yet (Discord: Kayphoon, 待我处理和未读回复
// 也放在一起), so what is happening reads before what exists. Only other
// chats are listed: the open one shows its own state in the chat, and a
// send there must not shift the list. Empty, the group is not drawn.

// The group's parts, in the order they are drawn.
const (
	sbStNeeds = iota
	sbStRunning
	sbStUnread
	sbStKinds // how many
)

// sbStUnreadMax caps the unread part: it is a glance at what just came
// back, and old marks nobody goes back to must not push the projects
// down. Every unread chat keeps its dot in its project.
const sbStUnreadMax = 5

type sbStatusRow struct {
	t    api.Thread // a copy: the rows outlive a.threads while the group glides shut
	kind int
}

type sbStatusHKey struct{}

// sbHasActiveSubagent reports whether an Alma chat thread has an actively
// running background Task subagent or working/starting Lead child threads.
func (a *App) sbHasActiveSubagent(id string) bool {
	return a.msgSubHasRunning(id) || a.leadHasWorkingChildren(id)
}

// sbHasAnyActiveSubagent reports whether any Alma chat thread currently has
// an active subagent or working Lead child.
func (a *App) sbHasAnyActiveSubagent() bool {
	return a.msgSubHasAnyRunning() || a.leadHasAnyWorkingAlmaLead()
}

// sbThreadWorking reports whether thread id is actively working — either its
// main agent is generating or a subagent/Lead child inside it is working.
func (a *App) sbThreadWorking(id string) bool {
	return a.generating[id] || a.sbHasActiveSubagent(id)
}

// sbStatusRows is the group's rows, needs-you first, then running, then
// unread, each part in the sidebar's order.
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
	listed := a.sb.proj.statusListed
	if len(needs) == 0 && len(a.generating) == 0 && len(a.unread) == 0 && !a.sbHasAnyActiveSubagent() {
		if len(listed) > 0 {
			a.sb.proj.statusListed = nil
		}
		return nil
	}
	var n, r, u []sbStatusRow
	for i := range a.threads {
		t := &a.threads[i]
		// A chat opened from the group stays in it while its state lasts:
		// clicked, a Running row went from the list, and the group with it
		// when it was the only one, so a chat still working read as nowhere
		// (Discord: ndemonctur, 有正在执行的任务，但是不显示了). One that starts
		// while open (a send there) still keeps out, so the list never
		// shifts under the composer.
		if t.ID == a.current && !listed[t.ID] || t.ID == a.sb.pers.id && a.persCardShown() { // Alma's own card shows its spinner
			continue
		}
		switch {
		case needs[t.ID]:
			n = append(n, sbStatusRow{*t, sbStNeeds})
		case a.sbThreadWorking(t.ID):
			r = append(r, sbStatusRow{*t, sbStRunning})
		case a.threadUnread(t.ID) && len(u) < sbStUnreadMax:
			u = append(u, sbStatusRow{*t, sbStUnread})
		}
	}
	rows := append(append(n, r...), u...)
	if len(rows) != len(listed) || func() bool {
		for _, x := range rows {
			if !listed[x.t.ID] {
				return true
			}
		}
		return false
	}() {
		m := make(map[string]bool, len(rows))
		for _, x := range rows {
			m[x.t.ID] = true
		}
		a.sb.proj.statusListed = m
	}
	return rows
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
	// Worked out from the rows, not measured: a layout is read a frame
	// late, and the Running rows' spinners only repaint, so with no
	// rebuild after a row came in the group stayed clipped at its old
	// height, the third chat cut in half (Discord: ndemonctur).
	folds := a.sbStatusFolds()
	s.statusH = sbStatusHeight(rows, folds)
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
		inner := ui.Column(c.Key("sbStatusInner")).Shrink(0).Padding(0, 0, sbStPadBot, 0)
		inner.Children(func() {
			section := func(kind int, title string) {
				n := 0
				for _, r := range rows {
					if r.kind == kind {
						n++
					}
				}
				if n == 0 {
					return
				}
				if a.sbStatusHead(c, p, kind, title, n, rows[0].kind != kind, folds[kind]) {
					a.sbStatusFoldToggle(kind)
				}
				if folds[kind] {
					return
				}
				for _, r := range rows {
					if r.kind == kind {
						a.sbStatusRow(c, p, r)
					}
				}
			}
			section(sbStNeeds, i18n.T("sidebar.status.needsYou", "Needs you"))
			section(sbStRunning, i18n.T("sidebar.status.running", "Running"))
			section(sbStUnread, i18n.T("sidebar.status.unread", "Unread replies"))
		})
	})
}

// The group's measures, as sbStatusSection draws them.
const (
	sbStHdrH     = 22 // a part's title
	sbStHdrUnder = 28 // a part's title under another part
	sbStPadBot   = 6
)

// sbStatusHeight is how tall the group's rows draw: each part's title,
// its rows unless it is folded, and the padding under them.
func sbStatusHeight(rows []sbStatusRow, folds [sbStKinds]bool) float32 {
	if len(rows) == 0 {
		return 0
	}
	h := float32(sbStPadBot)
	for i, r := range rows {
		if i == 0 || rows[i-1].kind != r.kind {
			if i == 0 {
				h += sbStHdrH
			} else {
				h += sbStHdrUnder
			}
		}
		if !folds[r.kind] {
			h += mgNavSubH
		}
	}
	return h
}

// sbStatusFold is which parts are folded, remembered over a restart: many
// chats at work at once pushed the projects off the screen (Discord: 毛丁).
type sbStatusFold struct {
	read bool
	on   [sbStKinds]bool
}

var sbStatusFoldKeys = [sbStKinds]string{
	sbStNeeds:   "alma.sidebar.status.needsFolded",
	sbStRunning: "alma.sidebar.status.runningFolded",
	sbStUnread:  "alma.sidebar.status.unreadFolded",
}

func (a *App) sbStatusFolds() [sbStKinds]bool {
	f := &a.sb.proj.statusFold
	if !f.read {
		f.read = true
		for k, key := range sbStatusFoldKeys {
			var v string
			f.on[k] = artPrefGet(key, &v) && v == "1"
		}
	}
	return f.on
}

func (a *App) sbStatusFoldToggle(kind int) {
	f := &a.sb.proj.statusFold
	f.on[kind] = !f.on[kind]
	hdsPrefFlag(sbStatusFoldKeys[kind], f.on[kind])
}

// sbStatusHead is a part's title: a click folds the part. Folded, it says
// how many chats it holds; the chevron shows then and under the pointer, as
// on Herdr's Working (hdsFoldHead).
func (a *App) sbStatusHead(c *ui.Context, p *theme.Palette, kind int, title string, n int, under, folded bool) bool {
	hdr := ui.ButtonBase(c.Key("hdr" + title)).FillWidth().Height(sbStHdrH).PaddingX(8).Gap(6).AlignItems(ui.Center).Label(title)
	if under {
		hdr.Height(sbStHdrUnder).Padding(6, 8, 0, 8) // a part under another: a breath between the two
	}
	hov := hdr.Hovered()
	hdr.Children(func() {
		sbSectionTitle(c, p, title)
		if folded {
			ui.Text(c, strconv.Itoa(n)).FontSize(mgTextLabel).LineHeight(1.43).FontFeatures("tnum").TextColor(p.MutedForeground).NoWrap()
		}
		ui.Box(c).Grow(1)
		rot, o := float32(0), float32(0)
		if folded {
			rot = -90
		}
		if hov || folded || hdr.FocusVisible() {
			o = 1
		}
		ic := ui.Icon(c.Key("chev"), hdsIChevronDown).Size(11, 11).Shrink(0).TextColor(p.MutedForeground)
		if rot = ic.AnimateWith(hdsChevronKey{}, rot, sbPinChevDur, twEaseOut); rot != 0 {
			ic.Rotate(rot)
		}
		if o = ic.AnimateWith(hdsDimKey{}, o, 150*time.Millisecond, twEaseOut); o < 1 {
			ic.Opacity(o)
		}
	})
	return hdr.Clicked()
}

// sbStatusRow is one chat of the group: its state, title and project, as
// a pinned row is drawn.
func (a *App) sbStatusRow(c *ui.Context, p *theme.Palette, r sbStatusRow) {
	t := &r.t
	id := t.ID
	row := ui.ButtonBase(c.Key("st" + id)).Height(mgNavSubH).Radius(mgNavSubRadius).PaddingX(8).Gap(8).AlignItems(ui.Center).Label(sbTitle(t))
	hovered := row.Hovered()
	active := a.current == id
	sideActive := !active && a.ux34IsOpenSide(id)
	switch {
	case active:
		row.Background(mgNavHl(p))
	case sideActive:
		sbSideOnLook(row, p)
	case hovered:
		row.Background(sbHoverFill(p).Alpha(0.6))
	}
	row.Transition(colorFade(rowDuration))
	fg := mgCtlFg(p)
	if hovered || active || sideActive {
		fg = p.Foreground
	}
	fg = fadeColor(row, fgKey{}, fg, hoverDuration)
	row.Children(func() {
		ui.Box(c).Size(12, 12).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			switch r.kind {
			case sbStNeeds:
				dot := sbAmber
				if p.Dark {
					dot = ui.Hex("#d3bf95")
				}
				ui.Box(c).Size(6, 6).Radius(3).Background(dot)
			case sbStRunning:
				p3ClockSpinner(c).FontSize(textXs).LineHeight(lhXs)
			default:
				ui.Box(c).Size(6, 6).Radius(3).Background(a.ux26DotColor(p, id)).Tooltip(a.ux26DotTip(id))
			}
		})
		a.gwcRedact(ui.Text(c, sbTitle(t)).Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.Start).MaxLines(1).Ellipsis("…").FontSize(sbProjTitleFs).LineHeight(1.3).
			TextColor(fg), fg, gwcBar)
		a.gwcRedact(ui.Text(c, a.sbWsDisplayName(t.WorkspaceID)).MaxLines(1).Ellipsis("…").Shrink(2).MinWidth(0).MaxWidth(90).
			FontSize(mgTextLabel).LineHeight(1.43).TextColor(p.MutedForeground), p.MutedForeground, gwcBar)
	})
	if row.Clicked() && !active {
		a.ux21OpenRow(id)
		// The group lists chats of every workspace: the footer's workspace
		// follows to the one the chat is in, and the tree below opens on
		// its row (nt_follow.go; Discord: Sloan, 点击进行中的会话下方的工作区不会跳过去).
		a.ntFollowThread(id)
	}
	if row.RightClicked() {
		b := row.Bounds()
		x, y, _ := row.PointerPosition()
		a.sbOpenMenu(id, b.X+x, b.Y+y)
	}
}
