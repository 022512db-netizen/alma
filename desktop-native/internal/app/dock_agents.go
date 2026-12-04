package app

// The dock's Subagents tab ("右边的侧边栏能否有个sub agents？"): the
// subagents the chat started, newest first, each a quiet line with its
// state, its task and its kind. A click opens it (a herdr chat's subagent
// log, an Alma chat's tool call in the transcript); the panel glyph on
// hover shows what it made in Outputs. The tab is there once the chat has
// started one. Alma chats list the runs they dispatched too, under a
// heading of their own.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// artAgentTasks is the subagents (and an Alma chat's dispatched runs) of
// the chat the dock is on, worked out with the Outputs tab's memo.
func (a *App) artAgentTasks(s *artState) []outTask {
	if !s.hd {
		if id := a.artChatThread(s); id != "" && a.states[id] != nil && a.states[id].data != nil {
			_, tasks := a.artOutputs(s, id, a.states[id].data.Messages)
			return tasks
		}
		return nil
	}
	hs := a.hdcSt()
	sel := a.hdcSelection()
	if sel == nil || hs.store == nil || hs.key != sel.HostID+":"+sel.Pane.ID {
		return nil
	}
	ps := hs.pane(sel)
	st := hs.store.State()
	_, tasks := a.hdcOutputs(ps, herdr.WithCommandEchoes(st.Items, st.Queued, ps.echoes))
	return tasks
}

// artChatThread is the Alma chat whose transcript the Subagents and
// Outputs tabs read: the chat on screen. s.threadID is set only once a
// workspace binds, so a chat with no folder showed nothing — or, after a
// switch, the last bound chat's subagents (Discord: GuanM).
func (a *App) artChatThread(s *artState) string {
	if id := a.artThread(); id != "" && !artIsHd(id) {
		return id
	}
	return s.threadID
}

// artAgentsFrame keeps the tab shown while the chat has a subagent.
func (a *App) artAgentsFrame() {
	s := a.artS()
	s.agentsVisible = len(a.artAgentTasks(s)) > 0
}

func (a *App) artAgentsTab(c *ui.Context, p *theme.Palette, s *artState) {
	tasks := a.artAgentTasks(s)
	ui.Column(c.Key("art-agents")).Grow(1).FillWidth().FillHeight().MinHeight(0).Padding(9.75, 9.75, 0, 9.75).Gap(9.75).Children(func() {
		ui.Row(c.Key("head")).FillWidth().Height(25.25).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("outputs.subagents", "Subagents")).Grow(1).Shrink(1).MinWidth(0).Padding(0, 0, 0, 6.5).
				FontSize(textSm).LineHeight(lhSm).FontWeight(600).TextColor(p.Foreground).SingleLine().Ellipsis("…").TextAlign(ui.Start)
		})
		if len(tasks) == 0 {
			outEmpty(c, p, i18n.T("outputs.noSubtasks", "No subtasks yet"))
			return
		}
		ui.Scroll(c.Key("list")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(1.625).Padding(0, 0, 9.75, 0).Children(func() {
				head := false
				for i := range tasks {
					t := &tasks[i]
					if t.run && !head {
						// Only an Alma chat dispatches runs: a heading
						// parts them from its subagents.
						head = true
						ui.Text(c.Key("runs-head"), i18n.T("outputs.dispatched", "Dispatched runs")).Padding(9.75, 6.5, 3.25, 6.5).
							FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground).TextAlign(ui.Start)
					}
					a.artAgentRow(c.Key("t:"+t.id), p, s, t)
				}
			})
		})
	})
}

// artAgentRow is one subagent: state, task, kind; Outputs on hover.
func (a *App) artAgentRow(c *ui.Context, p *theme.Palette, s *artState, t *outTask) {
	row := ui.Row(c).FillWidth().Height(32).AlignItems(ui.Center).Radius(radiusMd)
	hot := row.Hovered()
	if hot {
		row.Background(rowHover(p))
	}
	row.Transition(colorFade(hoverDuration))
	row.Children(func() {
		b := ui.ButtonBase(c.Key("open")).Grow(1).Shrink(1).MinWidth(0).FillHeight().Padding(0, 4.875, 0, 8.125).Gap(8.125).
			AlignItems(ui.Center).Label(t.title)
		if b.Clicked() && t.open != nil {
			t.open()
		}
		b.Children(func() {
			outTaskState(c, p, t, 13)
			fg := p.Foreground
			if !t.running {
				fg = p.Foreground.Alpha(.85)
			}
			ui.Text(c, t.title).Grow(1).Shrink(1).MinWidth(0).FontSize(textSm).LineHeight(lhSm).TextColor(fg).
				SingleLine().Ellipsis("…").TextAlign(ui.Start)
			if t.kind != "" {
				ui.Text(c, t.kind).Shrink(0).MaxWidth(120).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
					SingleLine().Ellipsis("…")
			}
		})
		if t.output == nil {
			ui.Box(c.Key("pad")).Width(4.875).Shrink(0)
			return
		}
		o := ui.ButtonBase(c.Key("outputs")).Size(24, 24).Shrink(0).Margin(0, 4.875, 0, 0).Radius(radiusSm).
			AlignItems(ui.Center).Justify(ui.Center).Label(i18n.T("outputs.pick", "Show outputs of") + ": " + t.title)
		szTitleTip(c, p, o, i18n.T("outputs.files", "Outputs"))
		if o.Hovered() {
			o.Background(p.Foreground.Alpha(.06))
		}
		o.Opacity(0)
		if hot {
			o.Opacity(1)
		}
		o.Children(func() {
			ui.Icon(c, outIPanel).Size(12, 12).TextColor(p.MutedForeground)
		})
		if o.Clicked() {
			a.artAgentsShowOutputs(s, t.id)
		}
	})
}

// artAgentsShowOutputs moves the dock to Outputs, on subagent id's.
func (a *App) artAgentsShowOutputs(s *artState, id string) {
	s.outputs.task, s.outputs.sel, s.outputs.pick = id, "", false
	a.artSetTab(artTabOutputs)
}
