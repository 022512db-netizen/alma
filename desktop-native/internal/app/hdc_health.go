package app

// Abnormal-state recovery bars for Herdr Chat (Discord: Taichi94):
//
//  - Usage limit reached: shows the quota limit + reset time, with actions to
//    switch model immediately (opens the native composer model picker), arm an
//    automatic "Continue" send at reset time, or dismiss for manual handling.
//  - Disconnected agent: shows that the agent exited to a bare shell, with a
//    one-click Resume (or Resume & Send if a draft is ready) action that runs
//    the agent's resume command via /api/herdr/restart-agent.

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func hdcHealthKey(pane herdr.ChatPane) string {
	if pane.Disconnected != nil {
		return "disc:" + pane.Disconnected.Agent + ":" + pane.Disconnected.SessionID + ":" + pane.Disconnected.Command
	}
	if pane.UsageLimit != nil {
		return "limit:" + pane.UsageLimit.Message + ":" + pane.UsageLimit.ResetText
	}
	return ""
}

func hdcFormatResetLabel(ul *herdr.PaneUsageLimit) string {
	if ul == nil {
		return ""
	}
	if ul.ResetText != "" {
		return ul.ResetText
	}
	if ul.ResetAt > 0 {
		return time.UnixMilli(ul.ResetAt).Local().Format("3:04 PM")
	}
	return ""
}

func hdcUsageLimitResumeAt(ul *herdr.PaneUsageLimit) int64 {
	now := time.Now()
	if ul != nil && ul.ResetAt > now.UnixMilli() {
		// Margin of 30s past reset, matching Alma main chat (ux33Margin).
		return ul.ResetAt + int64(30*time.Second/time.Millisecond)
	}
	return now.Add(15 * time.Minute).UnixMilli()
}

// hdcUsageLimitBar renders the quiet monochrome recovery card above the
// composer when a Herdr agent hits its provider/plan usage limit.
func (a *App) hdcUsageLimitBar(c *ui.Context, p *theme.Palette, s *hdcState, ps *hdcPaneSt) {
	sel := ps.sel
	if sel == nil || sel.Pane.UsageLimit == nil {
		return
	}
	pane := sel.Pane
	ul := pane.UsageLimit
	d := s.draft(ps.key)
	agent := herdr.SlashAgent(pane.Agent, pane.SessionAgent)
	_, canSwitchModel := herdr.AgentModelSwitch(agent)
	sched := pane.ScheduledResume
	resetLabel := hdcFormatResetLabel(ul)

	title := i18n.T("herdr.health.usageLimitTitle", "Usage limit reached")
	if resetLabel != "" {
		title = i18n.T("herdr.health.usageLimitResets", "Usage limit reached · Resets at {{time}}", "time", resetLabel)
	}

	ui.Column(c.Key("hdc-usage-limit")).FillWidth().Gap(8.125).Radius(16.25).Border(1, p.Border).
		Background(p.Background.Alpha(.95)).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, .08)).Padding(9.75, 11.375).Children(func() {
		ui.Row(c.Key("top")).FillWidth().AlignItems(ui.Start).Gap(6.5).Children(func() {
			ui.Icon(c, hdciTriangleAlert).Size(12, 12).TextColor(p.MutedForeground).Shrink(0).Margin(2.5, 0, 0, 0)
			ui.Column(c.Key("copy")).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(13).FontWeight(500).LineHeight(1.35).TextColor(p.Foreground).TextAlign(ui.Start)
				if msg := strings.TrimSpace(ul.Message); msg != "" {
					ui.Text(c, msg).FontSize(12).LineHeight(1.4).TextColor(p.MutedForeground).TextAlign(ui.Start)
				}
				if sched != nil && sched.SendAt > 0 {
					at := time.UnixMilli(sched.SendAt).Local().Format("3:04 PM")
					ui.Text(c, i18n.T("herdr.health.resumesAt", "Scheduled to resume automatically at {{time}}", "time", at)).
						FontSize(11.5).LineHeight(1.35).TextColor(p.MutedForeground).TextAlign(ui.Start)
				}
			})
			if (ghostIcon{w: 19.5, radius: radiusMd, icon: 11.375, fg: p.MutedForeground, hoverFg: p.Foreground}).
				build(c.Key("dismiss"), p, hdciX, i18n.T("herdr.health.dismiss", "Handle manually")).Clicked() {
				ps.dismissedHealth = hdcHealthKey(pane)
			}
		})
		ui.Row(c.Key("btns")).Gap(6.5).AlignItems(ui.Center).Children(func() {
			if canSwitchModel && d != nil {
				if hdcOutlineBtn(c.Key("switch-model"), p, hdciSparkles, i18n.T("herdr.health.switchModel", "Switch model")).Clicked() {
					d.picker.mpop.open = true
				}
			}
			if sched != nil {
				btn := hdcOutlineBtn(c.Key("cancel-resume"), p, hdciX, i18n.T("herdr.health.cancelResume", "Don't auto-resume")).Disabled(ps.schedBusy)
				if btn.Clicked() && !ps.schedBusy && sel.Backend != nil {
					ps.schedBusy = true
					b, paneID := sel.Backend, pane.ID
					go func() {
						ctx, cancel := context.WithTimeout(a.ctxOrBg(), 10*time.Second)
						defer cancel()
						err := b.CancelScheduledResume(ctx, paneID)
						a.update(func() {
							ps.schedBusy = false
							if err != nil {
								a.showError(err.Error())
							}
						})
					}()
				}
			} else {
				targetMs := hdcUsageLimitResumeAt(ul)
				atLabel := time.UnixMilli(targetMs).Local().Format("3:04 PM")
				lbl := i18n.T("herdr.health.resumeAt", "Resume at {{time}}", "time", atLabel)
				btn := hdcOutlineBtn(c.Key("sched-resume"), p, hdciRotateCw, lbl).Disabled(ps.schedBusy)
				if btn.Clicked() && !ps.schedBusy && sel.Backend != nil {
					ps.schedBusy = true
					b, paneID, text := sel.Backend, pane.ID, hdcContinuePrompt()
					go func() {
						ctx, cancel := context.WithTimeout(a.ctxOrBg(), 10*time.Second)
						defer cancel()
						err := b.ScheduleResume(ctx, paneID, targetMs, text)
						a.update(func() {
							ps.schedBusy = false
							if err != nil {
								a.showError(err.Error())
								return
							}
							a.showToast(i18n.T("herdr.health.resumeScheduled", "Will resume at {{time}}", "time", atLabel))
						})
					}()
				}
			}
		})
	})
}

// hdcDisconnectedBar renders the quiet monochrome recovery card above the
// composer when a Herdr agent disconnected/exited to a bare shell.
func (a *App) hdcDisconnectedBar(c *ui.Context, p *theme.Palette, s *hdcState, ps *hdcPaneSt, showScreen func()) {
	sel := ps.sel
	if sel == nil || sel.Pane.Disconnected == nil {
		return
	}
	pane := sel.Pane
	disc := pane.Disconnected
	d := s.draft(ps.key)
	name := pane.AgentName()
	title := i18n.T("herdr.health.disconnectedTitle", "{{name}} disconnected", "name", name)

	ui.Column(c.Key("hdc-disconnected")).FillWidth().Gap(8.125).Radius(16.25).Border(1, p.Border).
		Background(p.Background.Alpha(.95)).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, .08)).Padding(9.75, 11.375).Children(func() {
		ui.Row(c.Key("top")).FillWidth().AlignItems(ui.Start).Gap(6.5).Children(func() {
			ui.Icon(c, hdciTriangleAlert).Size(12, 12).TextColor(p.MutedForeground).Shrink(0).Margin(2.5, 0, 0, 0)
			ui.Column(c.Key("copy")).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(13).FontWeight(500).LineHeight(1.35).TextColor(p.Foreground).TextAlign(ui.Start)
				if disc.Reason != "" {
					ui.Text(c, disc.Reason).FontSize(12).LineHeight(1.4).TextColor(p.MutedForeground).TextAlign(ui.Start)
				}
				if disc.Command != "" {
					ui.Text(c, disc.Command).Selectable().Font(theme.FontMono).FontSize(11).LineHeight(1.35).
						TextColor(p.MutedForeground.Alpha(.75)).TextAlign(ui.Start)
				}
			})
		})
		ui.Row(c.Key("btns")).Gap(6.5).AlignItems(ui.Center).Children(func() {
			if pane.CanRestart() {
				hasDraft := d != nil && d.canSend()
				lbl := i18n.T("herdr.health.resume", "Resume {{name}}", "name", name)
				if hasDraft {
					lbl = i18n.T("herdr.health.resumeAndSend", "Resume & Send")
				}
				if hdcOutlineBtn(c.Key("resume"), p, hdciRotateCw, lbl).Clicked() {
					thenPrompt := ""
					if hasDraft {
						thenPrompt = hdcJoinMessage(d.atts, d.text)
						if len(d.cites) > 0 {
							thenPrompt = hdcCitesSend(d.cites, thenPrompt)
						}
						if d.quote != nil {
							thenPrompt = hdQuoteSend(d.quote, thenPrompt)
						}
						d.text, d.atts, d.cites, d.quote, d.caret = "", nil, nil, nil, 0
						hdcPrefDel(hdcDraftKey(ps.key))
					}
					a.hdcRestartAgent(sel, thenPrompt)
				}
			}
			if hdcOutlineBtn(c.Key("screen"), p, hdciSquareTerminal, i18n.T("herdr.pane.showScreen", "Show terminal")).Clicked() {
				showScreen()
			}
		})
	})
}
