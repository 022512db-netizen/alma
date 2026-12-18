package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// botAuthorBadge renders the bot identity header above an assistant message
// whenever metadata.botAuthor is set (Bot Rooms, custom Bot DMs, Team).
func (a *App) botAuthorBadge(c *ui.Context, p *theme.Palette, m *api.Message) {
	if m.Role() != "assistant" {
		return
	}
	var ba api.BotAuthorMeta
	if !m.Metadata.Get("botAuthor", &ba) || ba.Name == "" {
		return
	}
	colorHex := ""
	if ba.Color != nil {
		colorHex = *ba.Color
	}
	seed := ba.Slug
	if seed == "" {
		seed = ba.Name
	}
	ui.Row(c.Key("bot-author-"+m.ID)).Padding(0, 13, 0, 13).Margin(0, 0, 3.25, 0).Gap(6).AlignItems(ui.Center).Children(func() {
		botAvatar(c.Key("av"), p, ba.Avatar, colorHex, seed, 18, false)
		ui.Text(c, ba.Name).FontSize(textXs).FontWeight(600).LineHeight(lhXs).TextColor(p.Foreground).Unselectable()
		if ba.Slug != "" {
			ui.Text(c, "@"+ba.Slug).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Unselectable()
		}
	})
}

// botTypingBanner displays which bot is currently responding in a room or DM.
func (a *App) botTypingBanner(c *ui.Context, p *theme.Palette, ts *threadState) {
	if ts == nil || !a.generating[ts.id] {
		return
	}
	ba := a.bots.speaking[ts.id]
	if ba == nil || ba.Name == "" {
		return
	}
	colorHex := ""
	if ba.Color != nil {
		colorHex = *ba.Color
	}
	seed := ba.Slug
	if seed == "" {
		seed = ba.Name
	}
	ui.Row(c.Key("bot-typing-"+ts.id)).Margin(0, 0, 6.5, 0).Padding(4, 9.75).Gap(6.5).AlignItems(ui.Center).
		Radius(radiusMd).Background(p.Muted.Alpha(.45)).Border(1, p.Border.Alpha(.5)).Children(func() {
		botAvatar(c.Key("av"), p, ba.Avatar, colorHex, seed, 18, true)
		ui.Text(c, i18n.T("bots.responding", "{{name}} is responding…", "name", ba.Name)).
			FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Unselectable()
	})
}

// botRoomBanner renders the multi-bot Room header, member roster, floor controls,
// and collapsible Goal Blackboard above the message list.
func (a *App) botRoomBanner(c *ui.Context, p *theme.Palette, ts *threadState) {
	if ts == nil {
		return
	}
	room := a.botRoomFor(ts.id)
	if room == nil {
		return
	}
	a.botsEnsureMaps()
	T := i18n.T
	speakingID := ""
	if room.Runtime.SpeakingBotID != nil {
		speakingID = *room.Runtime.SpeakingBotID
	}
	if ba := a.bots.speaking[ts.id]; ba != nil && ba.BotID != "" {
		speakingID = ba.BotID
	}

	ui.Column(c.Key("room-banner-"+room.ThreadID)).Shrink(0).Margin(0, 13, 6.5, 13).Padding(8.5, 11).Gap(6.5).
		Radius(8.125).Background(p.Card).Border(1, p.Border).Children(func() {
		// Row 1: Room controls + member chips
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Wrap().Children(func() {
			// Member chips
			ui.Row(c).AlignItems(ui.Center).Gap(5.5).Wrap().Grow(1).MinWidth(0).Children(func() {
				for _, m := range room.Members {
					col := botReadableAccent(botAccentColor(m.Color, ui.Hex(botAvatarDefaultColor)), p)
					isSpeaking := speakingID == m.BotID
					bg := p.Muted.Alpha(.45)
					border := p.Border.Alpha(.6)
					if isSpeaking {
						bg = p.Foreground.Alpha(.08)
						border = col.Alpha(.75)
					}
					chip := ui.Row(c.Key("rm-mem-"+m.BotID)).Padding(2.5, 8).Gap(5).AlignItems(ui.Center).
						Radius(999).Background(bg).Border(1, border)
					chip.Children(func() {
						botAvatar(c.Key("av"), p, m.Avatar, m.Color, m.Slug, 16, isSpeaking)
						label := m.Name
						if m.Role == "lead" {
							label += " · " + T("bots.room.roleLead", "Lead")
						} else if m.Role == "reviewer" {
							label += " · " + T("bots.room.roleReviewer", "Rev")
						}
						if isSpeaking {
							label += " ●"
						}
						ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).Unselectable()
					})
				}
				// Add member toggle button
				addLabel := T("bots.room.addMember", "+ Member")
				if a.bots.roomMemberAddOpen == room.ThreadID {
					addLabel = T("bots.room.done", "Done")
				}
				if d6SmButton(c.Key("rm-add-toggle"), p, btnOutline, addLabel, false).Clicked() {
					if a.bots.roomMemberAddOpen == room.ThreadID {
						a.bots.roomMemberAddOpen = ""
					} else {
						a.bots.roomMemberAddOpen = room.ThreadID
					}
				}
			})

			// Mode / Turn Cap / Budget / Pause controls
			ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
				modeLabel := T("bots.room.mode", "Mode: {{mode}}", "mode", botRoomModeShortLabel(room.Mode))
				if d6SmButton(c.Key("rm-mode"), p, btnOutline, modeLabel, false).Clicked() {
					next := botNextRoomMode(room.Mode)
					tid := room.ThreadID
					go func() {
						if a.client != nil {
							_, _ = a.client.UpdateRoom(a.ctx, tid, map[string]any{"mode": next})
							a.update(func() { a.botsRefresh() })
						}
					}()
				}
				turnInfo := T("bots.room.turns", "{{used}}/{{max}} turns", "used", room.Runtime.ConsecutiveBotTurns, "max", room.MaxConsecutiveTurns)
				if room.BudgetUsd != nil {
					turnInfo += fmt.Sprintf(" · %s/%s", d6Money(room.SpentUsd), d6Money(*room.BudgetUsd))
				}
				ui.Text(c, turnInfo).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Unselectable()

				if room.Paused {
					if d6SmButton(c.Key("rm-resume"), p, btnPrimary, T("bots.room.resume", "Resume"), false).Clicked() {
						tid := room.ThreadID
						go func() {
							if a.client != nil {
								_, _ = a.client.ResumeRoom(a.ctx, tid)
								a.update(func() { a.botsRefresh() })
							}
						}()
					}
				} else {
					if d6SmButton(c.Key("rm-pause"), p, btnOutline, T("bots.room.pause", "Pause"), false).Clicked() {
						tid := room.ThreadID
						go func() {
							if a.client != nil {
								_, _ = a.client.PauseRoom(a.ctx, tid, "Paused by user")
								a.update(func() { a.botsRefresh() })
							}
						}()
					}
				}
				if room.Goal != nil {
					collapsed := a.bots.goalCollapsed[room.ThreadID]
					gl := T("bots.room.hideGoal", "Hide Goal")
					if collapsed {
						gl = T("bots.room.showGoal", "Show Goal")
					}
					if d6SmButton(c.Key("rm-goal-tog"), p, btnOutline, gl, false).Clicked() {
						a.bots.goalCollapsed[room.ThreadID] = !collapsed
					}
				}
			})
		})

		if room.Paused && room.PauseReason != nil && *room.PauseReason != "" {
			reason := *room.PauseReason
			if reason == "Paused by user" {
				reason = T("bots.room.pausedByUser", "Paused by user")
			}
			ui.Text(c, T("bots.room.pausedReason", "Paused: {{reason}}", "reason", reason)).FontSize(textXs).LineHeight(lhXs).TextColor(d6Amber(p))
		}

		// Inline member add/remove bar when open
		if a.bots.roomMemberAddOpen == room.ThreadID {
			inRoom := map[string]bool{}
			for _, m := range room.Members {
				inRoom[m.BotID] = true
			}
			ui.Row(c.Key("rm-mem-edit")).Padding(6, 0, 2, 0).Gap(6).Wrap().AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(p.Border.Alpha(.6)).Children(func() {
				ui.Text(c, T("bots.room.manageMembers", "Manage members:")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
				for _, b := range a.bots.bots {
					if !b.Enabled {
						continue
					}
					botID := b.ID
					tid := room.ThreadID
					if inRoom[botID] {
						if len(room.Members) > 1 {
							if botChipButton(c.Key("rm-rem-"+botID), p, btnOutline, b.Avatar, b.Color, b.Slug, "× "+b.Name, false).Clicked() {
								go func() {
									if a.client != nil {
										_, _ = a.client.RemoveRoomMember(a.ctx, tid, botID)
										a.update(func() { a.botsRefresh() })
									}
								}()
							}
						}
					} else {
						if botChipButton(c.Key("rm-add-"+botID), p, btnOutline, b.Avatar, b.Color, b.Slug, "+ "+b.Name, false).Clicked() {
							go func() {
								if a.client != nil {
									_, _ = a.client.AddRoomMember(a.ctx, tid, botID, "member")
									a.update(func() { a.botsRefresh() })
								}
							}()
						}
					}
				}
			})
		}

		// Goal Blackboard panel
		if g := room.Goal; g != nil && !a.bots.goalCollapsed[room.ThreadID] {
			a.botRoomGoalBoard(c, p, room, g)
		}
	})
}

func (a *App) botRoomGoalBoard(c *ui.Context, p *theme.Palette, room *api.BotRoom, g *api.BotGoal) {
	T := i18n.T
	ui.Column(c.Key("rm-goal-"+g.ID)).Padding(7.5, 0, 0, 0).Gap(5.5).
		BorderWidth(1, 0, 0, 0).BorderColor(p.Border.Alpha(.7)).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, T("bots.goal.title", "Goal: {{title}}", "title", g.Title)).FontSize(textSm).FontWeight(600).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
				ui.Box(c).Padding(1.5, 6.5).Radius(999).Background(p.Muted).Children(func() {
					ui.Text(c, botGoalStatusLabel(g.Status)).FontSize(10).LineHeight(1.3).TextColor(p.MutedForeground).Unselectable()
				})
			})
			ui.Row(c).AlignItems(ui.Center).Gap(5.5).Shrink(0).Children(func() {
				tid := room.ThreadID
				if g.Status == "planning" || g.Status == "awaiting_plan_ok" {
					if d6SmButton(c.Key("goal-start-"+g.ID), p, btnPrimary, T("bots.goal.start", "Start Goal"), false).Clicked() {
						go func() {
							if a.client != nil {
								_ = a.client.StartRoomGoal(a.ctx, tid)
								a.update(func() { a.botsRefresh() })
							}
						}()
					}
				}
				if g.Status == "executing" || g.Status == "review" {
					if d6SmButton(c.Key("goal-done-"+g.ID), p, btnOutline, T("bots.goal.markDone", "Mark Done"), false).Clicked() {
						go func() {
							if a.client != nil {
								_ = a.client.SetRoomGoalStatus(a.ctx, tid, "done")
								a.update(func() { a.botsRefresh() })
							}
						}()
					}
				}
			})
		})
		if strings.TrimSpace(g.Objective) != "" {
			ui.Text(c, g.Objective).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(2).Ellipsis("…")
		}
		if len(g.Tasks) > 0 {
			ui.Column(c).Gap(3.5).Children(func() {
				for _, t := range g.Tasks {
					icon := "○"
					col := p.MutedForeground
					switch t.Status {
					case "running":
						icon, col = "◐", p.Primary
					case "waiting_approval":
						icon, col = "⏸", d6Amber(p)
					case "review":
						icon, col = "◎", d6Amber(p)
					case "done":
						icon, col = "✓", ui.Hex("#16a34a")
					case "failed", "blocked":
						icon, col = "!", p.Destructive
					}
					ownerLabel := t.OwnerBotID
					if b := a.botByID(t.OwnerBotID); b != nil {
						ownerLabel = "@" + b.Slug
					}
					task := t
					ui.Row(c.Key("gt-"+task.ID)).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).
						Padding(3.5, 7.5).Radius(radiusMd).Background(p.Muted.Alpha(.35)).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(0).Children(func() {
							ui.Text(c, icon).FontSize(textXs).FontWeight(700).TextColor(col).Shrink(0)
							ui.Text(c, task.Title).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).MaxLines(1).Ellipsis("…").Shrink(1)
							ui.Text(c, ownerLabel).FontSize(10).LineHeight(1.3).TextColor(p.MutedForeground).Shrink(0)
							if len(task.DependsOn) > 0 {
								ui.Text(c, "← "+strings.Join(task.DependsOn, ",")).FontSize(10).LineHeight(1.3).TextColor(p.MutedForeground).Shrink(0)
							}
						})
						ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
							ui.Text(c, botTaskStatusLabel(task.Status)).FontSize(10).LineHeight(1.3).TextColor(col).Unselectable()
							if task.RunThreadID != nil && *task.RunThreadID != "" {
								runTID := *task.RunThreadID
								if d6SmButton(c.Key("gt-open-"+task.ID), p, btnOutline, T("bots.goal.run", "Run"), false).Clicked() {
									a.navigate(runTID)
								}
							}
						})
					})
				}
			})
		}
	})
}

// sbBotsSection renders a compact collapsible Bots & Rooms launcher inside the
// desktop sidebar so users can jump to any bot's 1:1 DM or collaborative Room.
func (a *App) sbBotsSection(c *ui.Context, p *theme.Palette, collapsed bool) {
	if collapsed || a.client == nil {
		return
	}
	if !a.bots.loaded && !a.bots.loading {
		a.botsRefresh()
	}
	T := i18n.T
	ui.Column(c.Key("sb-bots")).Shrink(0).Padding(0, 6.5, 4, 6.5).Gap(2).Children(func() {
		// Section header
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(3, 6).Children(func() {
			baseTitle := T("bots.sidebar.title", "Bots & Rooms")
			hdr := ui.ButtonBase(c.Key("sb-bots-toggle")).AlignItems(ui.Center).Gap(4.5).Label(baseTitle)
			if hdr.Clicked() {
				a.bots.sidebarOpen = !a.bots.sidebarOpen
				a.bots.sidebarTouched = true
			}
			hdr.Children(func() {
				arrow := "▸"
				if a.bots.sidebarOpen {
					arrow = "▾"
				}
				ui.Text(c, arrow).FontSize(10).TextColor(p.MutedForeground).Unselectable()
				title := baseTitle
				if n := len(a.bots.proposals); n > 0 {
					title = T("bots.sidebar.titleWithNew", "Bots & Rooms ({{count}} new)", "count", n)
				}
				ui.Text(c, title).FontSize(textXs).FontWeight(600).LineHeight(lhXs).TextColor(p.MutedForeground).Unselectable()
			})

			manageLabel := T("bots.sidebar.manage", "Manage")
			manage := ui.ButtonBase(c.Key("sb-bots-manage")).Padding(1.5, 5.5).Radius(radiusSm).Label(manageLabel)
			if manage.Hovered() {
				manage.Background(p.Accent)
			}
			if manage.Clicked() {
				a.showSettings("bots", "")
			}
			manage.Children(func() {
				ui.Text(c, manageLabel).FontSize(10).LineHeight(1.3).TextColor(p.MutedForeground).Unselectable()
			})
		})

		if !a.bots.sidebarOpen {
			return
		}

		// Bots list (enabled bots)
		for _, b := range a.bots.bots {
			if !b.Enabled {
				continue
			}
			bot := b
			active := bot.DmThreadID != nil && *bot.DmThreadID != "" && a.current == *bot.DmThreadID
			row := ui.ButtonBase(c.Key("sb-bot-"+bot.ID)).FillWidth().Padding(4, 7).Gap(6).AlignItems(ui.Center).Radius(radiusMd).Label(bot.Name)
			if active {
				row.Background(p.Accent)
			} else if row.Hovered() {
				row.Background(p.Accent.Alpha(.55))
			}
			if row.Clicked() {
				a.openBotDM(bot.ID)
			}
			row.ContextMenu(func(m *ui.Menu) {
				if m.Item(T("settings.bots.openDM", "Open 1:1 DM")).Chosen() {
					a.openBotDM(bot.ID)
				}
				if m.Item(T("settings.bots.editBotMenu", "Edit Bot…")).Chosen() {
					a.botsOpenEditor(bot.ID)
				}
				if !bot.IsDefault {
					m.Separator()
					if m.Item(T("settings.bots.deleteBotMenu", "Delete Bot…")).Chosen() {
						a.bots.del.ask(bot)
					}
				}
			})
			row.Children(func() {
				speaking := bot.DmThreadID != nil && *bot.DmThreadID != "" && a.generating[*bot.DmThreadID]
				botAvatar(c.Key("av"), p, bot.Avatar, bot.Color, bot.Slug, 18, speaking)
				ui.Text(c, bot.Name).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
				if bot.IsDefault {
					ui.Text(c, T("bots.sidebar.main", "main")).FontSize(10).TextColor(p.MutedForeground).Shrink(0)
				}
			})
		}

		// Rooms list
		for _, r := range a.bots.rooms {
			room := r
			active := a.current == room.ThreadID
			row := ui.ButtonBase(c.Key("sb-room-"+room.ThreadID)).FillWidth().Padding(4, 7).Gap(6).AlignItems(ui.Center).Radius(radiusMd).Label(room.Title)
			if active {
				row.Background(p.Accent)
			} else if row.Hovered() {
				row.Background(p.Accent.Alpha(.55))
			}
			if row.Clicked() {
				a.navigate(room.ThreadID)
			}
			row.Children(func() {
				ui.Text(c, "#").FontSize(textXs).FontWeight(700).TextColor(p.Primary).Shrink(0)
				ui.Text(c, room.Title).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
				ui.Text(c, fmt.Sprintf("%d", len(room.Members))).FontSize(10).TextColor(p.MutedForeground).Shrink(0)
			})
		}
	})
}

// botsOpenEditor opens Settings → Bots with botID's editor showing.
func (a *App) botsOpenEditor(botID string) {
	st := pageState[botsSettingsState](&a.sw, "bots")
	st.selectedBotID, st.loadedBotID = botID, ""
	a.showSettings("bots", "")
}

// botsSidebarDeleteDialog is the sidebar's "Delete {{bot}}?" alert.
func (a *App) botsSidebarDeleteDialog(c *ui.Context, p *theme.Palette) {
	a.botDeleteDialog(c, p, "sb-bot-del", &a.bots.del, func(id string) {
		client := a.client
		if client == nil {
			return
		}
		go func() {
			err := client.DeleteBot(a.ctx, id)
			a.update(func() {
				if err != nil {
					a.showError(err.Error())
					return
				}
				a.botsRefresh()
				if st, ok := a.sw.pages["bots"].(*botsSettingsState); ok {
					st.stale = true
				}
			})
		}()
	})
}
