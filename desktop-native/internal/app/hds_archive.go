package app

// Archived chats (electron/herdr/archive.ts): the computer's Alma closes
// idle chats in a workspace over its tab limit to free memory, and keeps
// each on a list to open again. Here: Archive in a chat's context menu,
// the list (More → Archived chats, or the row under the chats), and when
// chats are archived by themselves.

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type hdsArchive struct {
	open    bool
	pres    presence
	store   *herdr.Store
	host    string
	loading bool
	loaded  bool
	count   int // State.Archived when the list was read
	tried   int // State.Archived when the row last read the list itself
	// ws is the workspace the list was opened from: only its chats show.
	// "" is every workspace's, under a heading each.
	ws       string
	err      string
	list     []herdr.ArchivedChat
	settings herdr.ArchiveSettings
	busy     map[string]bool // chats being reopened or forgotten
	advanced bool
	maxTabs  g3NumDraft
	idle     g3NumDraft
}

// hdsArchivablePane is the pane a tab's Archive acts on: the tab's only
// pane, with an agent that can open its session again; "" otherwise.
func hdsArchivablePane(snap herdr.Snapshot, tabID string) string {
	var only *herdr.Pane
	for i := range snap.Panes {
		if snap.Panes[i].TabID != tabID {
			continue
		}
		if only != nil {
			return ""
		}
		only = &snap.Panes[i]
	}
	if only == nil || only.SessionID == "" {
		return ""
	}
	agent := only.Agent
	if agent != "omp" && only.SessionAgent != "" {
		agent = only.SessionAgent
	}
	if !herdr.Archivable(herdr.AgentKind(agent)) {
		return ""
	}
	return only.ID
}

// hdsArchivePane archives a chat: its tab closes, and it goes on the list.
func (a *App) hdsArchivePane(sel hdsSel, paneID string) {
	st := sel.Store
	if st == nil || paneID == "" {
		return
	}
	shown := a.hds.shownPane
	go func() {
		if err := st.ArchivePane(a.ctx, paneID); err != nil {
			a.hdsFail("herdr.archive.failed", "Couldn't archive it: {{error}}", err)
			return
		}
		a.update(func() {
			if shown == paneID && a.hds.shownPane == paneID {
				a.navigate("/agents")
			}
		})
	}()
}

// hdsOpenArchive shows the archived chats of the selected computer.
func (a *App) hdsOpenArchive(sel hdsSel) {
	if sel.Store == nil || sel.Host == nil {
		return
	}
	s := &a.hds.arch
	if s.store != sel.Store {
		s.list, s.loaded, s.err = nil, false, ""
	}
	s.open, s.store, s.host, s.advanced = true, sel.Store, sel.Host.ID, false
	s.ws = ""
	if w := a.hdsProjectOf(sel); w != nil {
		s.ws = w.ID
	}
	a.hdsArchiveLoad()
}

// hdsArchivePrefetch reads the list for the row under a workspace's chats,
// which counts only that workspace's, once per change in the total.
func (a *App) hdsArchivePrefetch(sel hdsSel) {
	s := &a.hds.arch
	if s.store != sel.Store {
		s.list, s.loaded, s.err, s.tried = nil, false, "", -1
		s.store, s.host = sel.Store, sel.Host.ID
	}
	n := sel.State.Archived
	if s.loading || s.tried == n || (s.loaded && s.count == n) {
		return
	}
	s.tried = n
	a.hdsArchiveLoad()
}

// hdsArchIn: whether an archived chat was in workspace w — by its id, or,
// when herdr no longer has that id, by its label.
func hdsArchIn(ch herdr.ArchivedChat, w *herdr.Workspace, snap *herdr.Snapshot) bool {
	if ch.WorkspaceID != "" && ch.WorkspaceID == w.ID {
		return true
	}
	return ch.Workspace != "" && ch.Workspace == w.Label &&
		(ch.WorkspaceID == "" || snap.FindWorkspace(ch.WorkspaceID) == nil)
}

func (a *App) hdsArchiveLoad() {
	s := &a.hds.arch
	st := s.store
	if st == nil || s.loading {
		return
	}
	s.loading = true
	go func() {
		settings, list, err := st.Archive(a.ctx)
		a.update(func() {
			s.loading = false
			if s.store != st {
				return
			}
			if err != nil {
				s.err = err.Error()
				return
			}
			s.err, s.loaded, s.list, s.settings, s.count = "", true, list, settings, len(list)
		})
	}()
}

func (a *App) hdsArchiveSet(v herdr.ArchiveSettings) {
	s := &a.hds.arch
	st := s.store
	if st == nil {
		return
	}
	s.settings = v
	go func() {
		got, err := st.SetArchiveSettings(a.ctx, v)
		a.update(func() {
			if s.store != st {
				return
			}
			if err != nil {
				s.err = err.Error()
				return
			}
			s.err, s.settings = "", got
		})
	}()
}

func (a *App) hdsArchiveBusy(id string, on bool) {
	s := &a.hds.arch
	if s.busy == nil {
		s.busy = map[string]bool{}
	}
	if on {
		s.busy[id] = true
	} else {
		delete(s.busy, id)
	}
}

func (a *App) hdsArchiveDrop(id string) {
	s := &a.hds.arch
	for i, ch := range s.list {
		if ch.ID == id {
			s.list = append(s.list[:i:i], s.list[i+1:]...)
			break
		}
	}
	s.count = len(s.list)
}

// hdsArchiveReopen opens a chat again in a new tab and shows it.
func (a *App) hdsArchiveReopen(ch herdr.ArchivedChat) {
	s := &a.hds.arch
	st, host := s.store, s.host
	if st == nil || s.busy[ch.ID] {
		return
	}
	a.hdsArchiveBusy(ch.ID, true)
	s.err = ""
	go func() {
		pane, err := st.ReopenArchived(a.ctx, ch.ID)
		a.update(func() {
			a.hdsArchiveBusy(ch.ID, false)
			if err != nil {
				s.err = i18n.T("herdr.archive.reopenFailed", "Couldn't open it again: {{error}}", "error", err.Error())
				return
			}
			a.hdsArchiveDrop(ch.ID)
			s.open = false
			a.hdsOpenPane(host, pane)
		})
	}()
}

func (a *App) hdsArchiveForget(ch herdr.ArchivedChat) {
	s := &a.hds.arch
	st := s.store
	if st == nil || s.busy[ch.ID] {
		return
	}
	a.hdsArchiveBusy(ch.ID, true)
	go func() {
		err := st.ForgetArchived(a.ctx, ch.ID)
		a.update(func() {
			a.hdsArchiveBusy(ch.ID, false)
			if err != nil {
				s.err = err.Error()
				return
			}
			a.hdsArchiveDrop(ch.ID)
		})
	}()
}

// hdsArchivedRow is the row under the chats that opens the list, while
// the computer has archived chats.
func (a *App) hdsArchivedRow(c *ui.Context, p *theme.Palette, sel hdsSel) {
	n := sel.State.Archived
	if n <= 0 || sel.Store == nil {
		return
	}
	// Under one workspace's chats it counts that workspace's archived ones.
	if w := a.hdsProjectOf(sel); w != nil {
		a.hdsArchivePrefetch(sel)
		s := &a.hds.arch
		if !s.loaded || s.store != sel.Store {
			return
		}
		n = 0
		for _, ch := range s.list {
			if hdsArchIn(ch, w, &sel.State.Snapshot) {
				n++
			}
		}
		if n == 0 {
			return
		}
	}
	label := i18n.T("herdr.archive.title", "Archived chats")
	h := ui.ButtonBase(c.Key("hds-archived")).FillWidth().Gap(6).Radius(6).Padding(3, 8).Margin(7, 0, 0, 0).AlignItems(ui.Center).Label(label)
	fg := p.Foreground.Alpha(0.45)
	if h.Hovered() {
		fg = p.Foreground.Alpha(0.7)
	}
	fg = fadeColor(h, fgKey{}, fg, 150*time.Millisecond)
	h.Children(func() {
		ui.Icon(c, artGIArchive).Size(12, 12).Shrink(0).TextColor(fg)
		ui.Text(c, label).FontSize(11.5).FontWeight(600).LineHeight(17.0 / 11.5).TextColor(fg)
		ui.Box(c).Grow(1)
		ui.Text(c, strconv.Itoa(n)).FontSize(11.5).LineHeight(17.0 / 11.5).FontFeatures("tnum").TextColor(fg)
	})
	if h.Clicked() {
		a.hdsOpenArchive(sel)
	}
}

// hdsArchiveDialog is the list: each chat with Reopen and Remove, whether
// idle chats are archived by themselves, and (under Advanced) when.
func (a *App) hdsArchiveDialog(c *ui.Context, p *theme.Palette, sel hdsSel) {
	s := &a.hds.arch
	open := s.open
	if open && sel.Store != s.store {
		s.open, open = false, false // another computer was picked
	}
	if open && s.loaded && !s.loading && sel.State.Archived != s.count {
		a.hdsArchiveLoad() // archived or reopened elsewhere
	}
	closeIt := func() { s.open = false }
	msgDialog(c, p, "hds-archive", &s.pres, open, closeIt, 460, func() {
		var w *herdr.Workspace
		if s.ws != "" {
			w = sel.State.Snapshot.FindWorkspace(s.ws)
		}
		desc := ""
		if w != nil {
			desc = w.Label
		}
		g4DlgHeader(c, p, i18n.T("herdr.archive.title", "Archived chats"), desc)
		ui.Column(c).Gap(9.75).Padding(0, 16.25).Children(func() {
			if s.loaded {
				ui.Row(c.Key("auto")).Gap(9.75).AlignItems(ui.Center).Children(func() {
					label := i18n.T("herdr.archive.auto", "Archive idle chats automatically")
					g4Sm(c, label, p.Foreground).Grow(1).MinWidth(0)
					if sSwitch(c.Key("auto-sw"), p, label, s.settings.Enabled) && open {
						v := s.settings
						v.Enabled = !v.Enabled
						a.hdsArchiveSet(v)
					}
				})
				a.hdsArchiveAdvanced(c, p, open)
			}
			a.hdsArchiveList(c, p, open, w, &sel.State.Snapshot)
			if s.err != "" {
				g4Xs(c, s.err, p.Destructive)
			}
		})
		g4DlgFooter(c, func() {
			if g4Btn(c, p, g4B{v: g4Outline, label: i18n.T("common.close", "Close")}).Clicked() && open {
				closeIt()
			}
		})
	})
}

func (a *App) hdsArchiveAdvanced(c *ui.Context, p *theme.Palette, open bool) {
	s := &a.hds.arch
	head := ui.ButtonBase(c.Key("adv")).AlignSelf(ui.Start).Gap(4.875).AlignItems(ui.Center).Label(i18n.T("herdr.archive.advanced", "Advanced"))
	fg := p.MutedForeground
	if head.Hovered() {
		fg = p.Foreground
	}
	head.Children(func() {
		g4Xs(c, i18n.T("herdr.archive.advanced", "Advanced"), fg)
		ic := ui.Icon(c.Key("adv-chev"), hdsIChevronDown).Size(12, 12).Shrink(0).TextColor(fg)
		rot := float32(-90)
		if s.advanced {
			rot = 0
		}
		if rot = ic.AnimateWith(hdsChevronKey{}, rot, 200*time.Millisecond, twEaseOut); rot != 0 {
			ic.Rotate(rot)
		}
	})
	if head.Clicked() && open {
		s.advanced = !s.advanced
	}
	if !s.advanced {
		return
	}
	disabled := !s.settings.Enabled
	field := func(key, label string, d *g3NumDraft, value, lo, hi float64, integer bool, set func(float64)) {
		ui.Row(c.Key(key)).Gap(9.75).AlignItems(ui.Center).Children(func() {
			g4Sm(c, label, p.Foreground).Grow(1).MinWidth(0)
			if v, ok := g3NumberInputStyled(c.Key(key+"-in"), p, d, value, lo, hi, integer, disabled, func(e ui.Element) {
				e.Width(78).TextAlign(ui.End)
			}); ok && open {
				set(v)
			}
		})
	}
	field("max", i18n.T("herdr.archive.maxTabs", "Tabs kept per workspace"), &s.maxTabs, float64(s.settings.MaxTabs), 1, 100, true, func(v float64) {
		n := s.settings
		n.MaxTabs = int(v)
		a.hdsArchiveSet(n)
	})
	s.idle.step = 0.5
	field("idle", i18n.T("herdr.archive.idleHours", "Hours idle before archiving"), &s.idle, s.settings.IdleHours, 0.25, 720, false, func(v float64) {
		n := s.settings
		n.IdleHours = v
		a.hdsArchiveSet(n)
	})
}

func (a *App) hdsArchiveList(c *ui.Context, p *theme.Palette, open bool, w *herdr.Workspace, snap *herdr.Snapshot) {
	s := &a.hds.arch
	if !s.loaded {
		if s.err == "" {
			g4Sm(c, i18n.T("common.loading", "Loading…"), p.MutedForeground).Padding(9.75, 0)
		}
		return
	}
	groups := hdsArchiveGroups(s.list, w, snap)
	if len(groups) == 0 {
		g4Sm(c, i18n.T("herdr.archive.empty", "No archived chats"), p.MutedForeground).Padding(9.75, 0)
		return
	}
	now := time.Now().UnixMilli()
	list := ui.Scroll(c.Key("arch-list")).FillWidth().MaxHeight(340).Margin(3.25, -6.5, 0, -6.5)
	list.Children(func() {
		ui.Column(c.Key("arch-in")).FillWidth().Gap(1.625).Children(func() {
			for i, g := range groups {
				if w == nil {
					top := float32(9.75)
					if i == 0 {
						top = 0
					}
					g4Xs(c, g.label, p.MutedForeground).FontWeight(600).MaxLines(1).Ellipsis("…").Padding(top, 6.5, 3.25, 6.5)
				}
				for _, ch := range g.chats {
					a.hdsArchiveItem(c, p, ch, now, open)
				}
			}
		})
	})
}

type hdsArchGroup struct {
	label string
	chats []herdr.ArchivedChat
}

// hdsArchiveGroups is the list as it shows: only w's chats when w is set,
// else every chat under its workspace, in the sidebar's workspace order
// (workspaces herdr no longer has last), newest first within each.
func hdsArchiveGroups(list []herdr.ArchivedChat, w *herdr.Workspace, snap *herdr.Snapshot) []hdsArchGroup {
	if w != nil {
		var in []herdr.ArchivedChat
		for _, ch := range list {
			if hdsArchIn(ch, w, snap) {
				in = append(in, ch)
			}
		}
		if len(in) == 0 {
			return nil
		}
		return []hdsArchGroup{{label: w.Label, chats: in}}
	}
	var out []hdsArchGroup
	at := map[string]int{}
	for i := range snap.Workspaces {
		ws := &snap.Workspaces[i]
		at["id:"+ws.ID] = len(out)
		out = append(out, hdsArchGroup{label: ws.Label})
	}
	for _, ch := range list {
		key := "id:" + ch.WorkspaceID
		if _, ok := at[key]; !ok || ch.WorkspaceID == "" {
			key = "label:" + ch.Workspace
		}
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key] = i
			label := ch.Workspace
			if label == "" {
				label = i18n.T("herdr.archive.noWorkspace", "Other")
			}
			out = append(out, hdsArchGroup{label: label})
		}
		out[i].chats = append(out[i].chats, ch)
	}
	kept := out[:0]
	for _, g := range out {
		if len(g.chats) > 0 {
			kept = append(kept, g)
		}
	}
	return kept
}

func (a *App) hdsArchiveItem(c *ui.Context, p *theme.Palette, ch herdr.ArchivedChat, now int64, open bool) {
	s := &a.hds.arch
	busy := s.busy[ch.ID]
	row := ui.Row(c.Key(ch.ID)).FillWidth().Gap(9.75).Padding(6.5, 6.5).Radius(swCardRadius).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(p.Muted.Alpha(0.5))
	}
	row.Transition(colorFade(hoverDuration))
	row.Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1.625).Children(func() {
			ui.Text(c, ch.Name()).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start).MaxLines(1).Ellipsis("…")
			// The workspace is the heading above it, or the dialog's.
			meta := hdsShortTime(ch.ArchivedAt.UnixMilli(), now)
			g4Xs(c, meta, p.MutedForeground).MaxLines(1).Ellipsis("…")
		})
		if g4Btn(c.Key("reopen"), p, g4B{v: g4Outline, sm: true, icon: artGIArchiveRestore,
			label: i18n.T("herdr.archive.reopen", "Reopen"), disabled: busy}).Clicked() && open {
			a.hdsArchiveReopen(ch)
		}
		if g4Btn(c.Key("forget"), p, g4B{v: g4Ghost, sm: true, icon: hdsIX, iconOnly: true,
			tip: i18n.T("herdr.archive.forget", "Remove from list"), disabled: busy, fg: p.MutedForeground}).Clicked() && open {
			a.hdsArchiveForget(ch)
		}
	})
}
