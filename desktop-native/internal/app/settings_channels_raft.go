package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Raft (raft.build): Alma joins a Raft server as an External Agent. The
// agent credential (sk_agent_*) comes from the Raft server's agent page;
// the server side is electron/channels/raft-bridge.ts.

const chRaftSite = "https://raft.build"

type chRaftState struct {
	status     *api.CHRaftStatus
	statusPoll chPoll
}

func (a *App) chRaftFetchStatus(rf *chRaftState) {
	client := a.client
	if client == nil {
		return
	}
	rf.statusPoll.busy = true
	go func() {
		r, err := client.CHRaftStatus(a.ctx)
		a.update(func() {
			rf.statusPoll.busy, rf.statusPoll.at = false, time.Now()
			rf.status = r
			if err != nil {
				rf.status = nil
			}
		})
	}()
}

func (a *App) chRaft(c *ui.Context, p *theme.Palette, st *chState) {
	s := &a.sw
	T := i18n.T
	rf := &st.rf
	on := s.on("raft.enabled")
	if on && a.client != nil && rf.statusPoll.due(c, 5*time.Second) {
		a.chRaftFetchStatus(rf)
	}
	if !on {
		rf.status, rf.statusPoll.at = nil, time.Time{}
	}
	if st.showToken == nil {
		st.showToken = map[string]bool{}
	}
	sStack(c, sgCardGap, func() {
		chCard(c.Key("rf-agent"), p, sgStackY, func() {
			chHeader(c, p, siChBot, 20, sgInlineX, "Raft", 0)
			ui.Column(c).Gap(sgStackY).Children(func() {
				if chSwitchRow(c, p, T("settings.raft.enable", "Connect to Raft"), T("settings.raft.enableDescription", ""), on, nil) {
					chUpdate(s, "raft", "enabled", !on)
				}
				if !on {
					return
				}
				ui.Column(c.Key("rf-cred")).Children(func() {
					sLabel(c, p, T("settings.raft.credential", "Agent Credential")).Margin(0, 0, sgListItemPad, 0)
					ui.Row(c).Gap(sgIconX).AlignItems(ui.Start).Children(func() {
						tok := s.str("raft.credential")
						in := chMonoInput(c.Key("tok"), p, &tok, "sk_agent_...")
						if !st.showToken["raft"] {
							in.Password()
						}
						if in.Changed() {
							chUpdate(s, "raft", "credential", tok)
						}
						if chEyeButton(c, p, st.showToken["raft"]) {
							st.showToken["raft"] = !st.showToken["raft"]
						}
					})
					ui.RichText(c).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Margin(sgIconX, 0, 0, 0).Children(func() {
						ui.Text(c, T("settings.raft.credentialHintBefore", "Create an External Agent on your server at")+" ")
						chLinkText(c, "raft.build", chRaftSite)
						ui.Text(c, T("settings.raft.credentialHintAfter", " and paste its credential here."))
					})
				})
				if s.str("raft.credential") != "" {
					chInnerCard(c.Key("rf-status"), p, func() { chRaftStatusRow(c, p, rf.status) })
				}
				a.chModelField(c.Key("rf-model"), p, st, "raft", T("settings.raft.defaultModel", "Default Model"),
					T("settings.raft.defaultModelDescription", ""), T("settings.raft.selectModelPlaceholder", "Select model..."))
			})
		})
		if !on {
			return
		}
		a.chBindings(c.Key("rf-bind"), p, st, "raft", T("settings.raft.conversation", "Conversation"), "#general")
	})
}

// chRaftStatusRow: connected as @agent on the server, connecting, or the error.
func chRaftStatusRow(c *ui.Context, p *theme.Palette, s *api.CHRaftStatus) {
	T := i18n.T
	col, text := chYellow, T("settings.raft.connecting", "Connecting...")
	switch {
	case s != nil && s.LastError != nil && *s.LastError != "":
		col, text = chRed, *s.LastError
	case s != nil && s.Connected && s.AgentName != nil:
		col = chGreen
		text = T("settings.raft.connectedAs", "Connected as @{{name}}", "name", *s.AgentName)
		if s.ServerName != nil && *s.ServerName != "" {
			text += " · " + *s.ServerName
		}
	}
	ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
		chDot(c, col)
		ui.Text(c, text).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(2)
	})
}
