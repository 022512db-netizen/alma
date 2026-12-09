package app

// Settings → General → Coding agents: the coding agents this computer has,
// each with a check, and the ones Alma can install, each with Install
// (X: @heyiwei5). It is herdr's own detection and install
// (/api/herdr/agents, /api/herdr/agents/install), so what shows as
// installed here is what a new tab can start, and an install shows its
// progress here and in the agents' setup card alike.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsAgentsAnchor is the row's anchor, for search and the New Tab menu.
const hdsAgentsAnchor = "settings-general-coding-agents"

// hdsAgentsLine is one agent in the list.
type hdsAgentsLine struct {
	kind      herdr.AgentKind
	title     string
	installed bool
	// job is this run's install of it, if any.
	job *herdr.AgentInstall
}

// hdsAgentsLines is st's agents for the list, in menu order: the installed
// ones and the ones Alma can install. nil when the host can't tell (not
// read yet, or an older Alma).
func hdsAgentsLines(st herdr.State) []hdsAgentsLine {
	if st.Installed == nil && st.Installable == nil {
		return nil
	}
	var out []hdsAgentsLine
	for _, k := range herdr.AgentKinds {
		l := hdsAgentsLine{kind: k.Kind, title: k.Title, installed: slices.Contains(st.Installed, k.Kind)}
		for i := range st.Setup.Agents {
			if st.Setup.Agents[i].Kind == k.Kind {
				j := st.Setup.Agents[i]
				l.job = &j
			}
		}
		if l.job != nil && l.job.Phase == "installed" {
			l.installed = true // before the next look at the computer says so
		}
		if !l.installed && l.job == nil && !slices.Contains(st.Installable, k.Kind) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// hdsAgentsMissing is whether Alma can install an agent st doesn't have.
func hdsAgentsMissing(st herdr.State) bool {
	for _, l := range hdsAgentsLines(st) {
		if !l.installed {
			return true
		}
	}
	return false
}

// hdsAgentsSetting draws the Coding agents row for this computer; nothing
// when its Alma can't tell which agents it has.
func (a *App) hdsAgentsSetting(c *ui.Context, p *theme.Palette) {
	if a.hds.reg == nil || a.rcRemote() {
		return
	}
	store, _ := a.hdsWatch(herdr.LocalHostID)
	if store == nil {
		return
	}
	o := &a.hds.ob
	o.init()
	// Looked at afresh each time Settings shows it: one installed in a
	// terminal since shows without restarting Alma.
	if now := time.Now(); now.Sub(o.listAsked) > 30*time.Second {
		o.listAsked = now
		store.RefreshAgents()
	}
	lines := hdsAgentsLines(store.State())
	if len(lines) == 0 {
		return
	}
	install := func(k herdr.AgentKind) {
		a.hdsOnboardRun(herdr.LocalHostID+"/"+string(k), func(ctx context.Context) error { return store.InstallAgent(ctx, k) })
	}
	busy := func(k herdr.AgentKind) bool { return o.busy[herdr.LocalHostID+"/"+string(k)] }
	a2Mark(c, p, hdsAgentsAnchor, sRowOf(c.Key("coding-agents"), p, sRowSpec{
		title: i18n.T("settings.general.codingAgents", "Coding agents"),
		below: func() { hdsAgentsList(c, p, lines, busy, install) },
	}))
}

// hdsAgentsList is the agents, one line each: its mark and name, then a
// check when installed, the install's progress, a failure with Try again,
// or Install.
func hdsAgentsList(c *ui.Context, p *theme.Palette, lines []hdsAgentsLine, busy func(herdr.AgentKind) bool, install func(herdr.AgentKind)) {
	ui.Column(c.Key("hds-agents")).Children(func() {
		for _, l := range lines {
			l := l
			working := busy(l.kind) || (l.job != nil && l.job.Busy())
			failed := !working && !l.installed && l.job != nil && l.job.Phase == "failed"
			ui.Row(c.Key("hds-agent-"+string(l.kind))).MinHeight(30).AlignItems(ui.Center).Gap(8.125).Children(func() {
				hdsAgentMark(c, p, string(l.kind), false, !l.installed)
				fg := p.Foreground
				if !l.installed {
					fg = p.MutedForeground
				}
				ui.Text(c, l.title).Grow(1).Shrink(1).MinWidth(0).FontSize(textSm).LineHeight(lhSm).TextColor(fg).TextAlign(ui.Start).MaxLines(1).Ellipsis("…")
				switch {
				case working:
					status := i18n.T("herdr.onboard.installing", "Installing")
					if j := l.job; j != nil && j.Step == "download" && j.Progress >= 0 {
						status = fmt.Sprintf("%d%%", int(j.Progress*100))
					}
					ui.Text(c, status).Shrink(0).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).NoWrap()
					hdsSpin(ui.Icon(c, hdsILoader2).Size(13, 13).Shrink(0).TextColor(p.MutedForeground))
				case l.installed:
					ui.Icon(c, hdsICheck).Size(13, 13).Shrink(0).TextColor(p.MutedForeground)
				case failed:
					head, _ := hdsOnboardFailure(l.job.Code, l.title)
					ui.Text(c, head).Shrink(1).MinWidth(0).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).MaxLines(1).Ellipsis("…")
					if sButton(c.Key("retry-"+string(l.kind)), p, btnOutlineSm, i18n.T("herdr.onboard.retry", "Try again"), false).Shrink(0).Clicked() {
						install(l.kind)
					}
				default:
					if sButton(c.Key("install-"+string(l.kind)), p, btnOutlineSm, i18n.T("settings.general.installAgent", "Install"), false).Shrink(0).Clicked() {
						install(l.kind)
					}
				}
			})
		}
	})
}
