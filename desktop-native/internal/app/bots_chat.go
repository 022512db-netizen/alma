package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// botAuthorBadge renders the bot identity header above an assistant message
// whenever metadata.botAuthor is set (Bot Rooms, custom Bot DMs, Team).
func (a *App) botAuthorBadge(c *ui.Context, p *theme.Palette, m *api.Message, streaming, last bool) {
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
		botAvatarLive(c.Key("av"), p, ba.Avatar, colorHex, seed, 18, a.botMessageMood(m, streaming, last), "msg-"+m.ID, false)
		ui.Text(c, ba.Name).FontSize(textXs).FontWeight(600).LineHeight(lhXs).TextColor(p.Foreground).Unselectable()
		if ba.Slug != "" {
			ui.Text(c, "@"+ba.Slug).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Unselectable()
		}
	})
}

// botTypingBanner is the one status line above the composer in a bot DM:
// plain inline text and the working spinner, no capsule chrome.
//
// A bot room is different: it shows who is speaking on that member's chip
// (pulsing dot + inline timer), so this line stays out of rooms — one
// status entry per turn, never two.
func (a *App) botTypingBanner(c *ui.Context, p *theme.Palette, ts *threadState) {
	if ts == nil || !a.generating[ts.id] {
		return
	}
	if a.botRoomFor(ts.id) != nil {
		return
	}
	ba := a.bots.speaking[ts.id]
	if ba == nil || ba.Name == "" {
		return
	}
	ui.Row(c.Key("bot-typing-"+ts.id)).Margin(0, 0, 6.5, 0).Padding(4, 9.75).Gap(6.5).AlignItems(ui.Center).Children(func() {
		ui.Text(c, i18n.T("bots.responding", "{{name}} is responding…", "name", ba.Name)).
			FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Unselectable()
		p3ClockSpinner(c)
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
						// A speaking bot's state lives here and nowhere else: a
						// pulsing dot on its avatar, and — active member only —
						// the elapsed time in plain 11px tabular text beside
						// its name. No separate "Working" bar, no second timer.
						av := ui.Box(c.Key("mem-av-"+m.BotID)).Size(16, 16).Shrink(0)
						av.Children(func() {
							botAvatarLive(c.Key("av"), p, m.Avatar, m.Color, m.Slug, 16, botMemberMood(room, m, isSpeaking), "chip-"+room.ThreadID, false)
							if isSpeaking {
								botSpeakingDot(c, room.ThreadID, m.BotID, col, p.Card)
							}
						})
						label := m.Name
						label += botRoomRoleSuffix(room.Mode, m.Role)
						ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).Unselectable()
						if isSpeaking {
							botSpeakingClock(c, p, room.ThreadID)
						}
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

			// Budget / Pause controls. A room is a group chat: who speaks
			// next is up to the bots, so there is no mode or turn count.
			ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
				if room.BudgetUsd != nil {
					ui.Text(c, fmt.Sprintf("%s/%s", d6Money(room.SpentUsd), d6Money(*room.BudgetUsd))).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Unselectable()
				}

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

// sbBotsSection is the sidebar's Bots and Rooms where the chats start:
// under Alma's card when the list shows her (sbBotsUnderCard), else at the
// top of the card as before.
func (a *App) sbBotsSection(c *ui.Context, p *theme.Palette, collapsed bool) {
	if collapsed || a.client == nil || a.sbBotsUnderCard() {
		return
	}
	// The projects list's insets, so these rows end where its rows do.
	ui.Column(c.Key("sb-bots-top")).Shrink(0).Padding(0, 8.125, 0, 6.5).Children(func() {
		a.sbBotsGroups(c, p)
	})
}

// sbBotsUnderCard reports whether Bots and Rooms go under Alma's card in
// the list (sbBotsGroups at each card), so her conversation stays on top
// (Discord: 一个喷嚏是思念): whenever the list draws her card.
func (a *App) sbBotsUnderCard() bool {
	if !a.persCardShown() {
		return false
	}
	switch a.sidebarMode {
	case "project", "gtd":
		return !a.selectMode
	}
	return a.threadsReady
}

// sbBotsGroups is Bots and Rooms as two groups that fold on their own, as
// a project does, each remembering it (settings.ui.botsSidebarSections):
// eight bots fold away and the rooms stay in view (Discord: 一个喷嚏是思念).
// Rooms shows once there is one.
func (a *App) sbBotsGroups(c *ui.Context, p *theme.Palette) {
	if a.client == nil {
		return
	}
	if !a.bots.loaded && !a.bots.loading {
		a.botsRefresh()
	}
	T := i18n.T
	ui.Column(c.Key("sb-bots")).Shrink(0).Padding(0, 0, 4, 0).Gap(2).Children(func() {
		title := T("bots.sidebar.bots", "Bots")
		if n := len(a.bots.proposals); n > 0 {
			title = T("bots.sidebar.botsWithNew", "Bots ({{count}} new)", "count", n)
		}
		open := a.sbBotsHeader(c, p, "bots", title, true)
		if open {
			for _, b := range a.bots.bots {
				if !b.Enabled {
					continue
				}
				bot := b
				active := bot.DmThreadID != nil && *bot.DmThreadID != "" && a.current == *bot.DmThreadID
				row := a.sbBotsRow(c, p, "sb-bot-"+bot.ID, bot.Name, active)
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
					if m.Item(T("bots.sidebar.newRoomWith", "New room with @{{slug}}", "slug", bot.Slug)).Chosen() {
						a.botsNewRoomOpen("bots", bot.ID)
					}
					if !bot.IsDefault {
						m.Separator()
						if m.Item(T("settings.bots.deleteBotMenu", "Delete Bot…")).Chosen() {
							a.bots.del.ask(bot)
						}
					}
				})
				row.Children(func() {
					botAvatarLive(c.Key("av"), p, bot.Avatar, bot.Color, bot.Slug, 16, a.botMoodOf(&bot), "sb", true)
					sbBotsRowText(c, p, bot.Name, active)
					if bot.IsDefault {
						ui.Text(c, T("bots.sidebar.main", "main")).FontSize(mgTextSub).LineHeight(1.4).TextColor(p.MutedForeground).Shrink(0)
					}
				})
			}
		}
		if len(a.bots.rooms) == 0 {
			return
		}
		if !a.sbBotsHeader(c, p, "rooms", T("bots.sidebar.rooms", "Rooms"), false) {
			return
		}
		for _, r := range a.bots.rooms {
			room := r
			active := a.current == room.ThreadID
			row := a.sbBotsRow(c, p, "sb-room-"+room.ThreadID, room.Title, active)
			if row.Clicked() {
				a.navigate(room.ThreadID)
			}
			row.Children(func() {
				ui.Box(c).Size(16, 16).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, luHash).Size(13, 13).TextColor(p.MutedForeground.Alpha(0.75))
				})
				sbBotsRowText(c, p, room.Title, active)
				ui.Text(c, fmt.Sprintf("%d", len(room.Members))).FontSize(mgTextSub).LineHeight(1.4).TextColor(p.MutedForeground).Shrink(0)
			})
		}
	})
}

// sbBotsHeader draws a group's header, Manage after Bots', and reports
// whether the group is open; a click folds or opens it. Under the pointer
// a + shows before Manage (or at Rooms' end): New room, whose popover
// drops from the header (bots_newroom.go).
func (a *App) sbBotsHeader(c *ui.Context, p *theme.Palette, key, title string, manage bool) bool {
	open := a.sbBotsOpen(key)
	// Laid out as a project's header (sbGroupHeader): a 30 row from the
	// list's edge, the fold chevron where a project's folder is and the
	// title at a project's name size, so Bots reads as one more group of
	// the list, not a smaller label over it (Discord: WuSix).
	row := ui.Row(c.Key("sb-bots-h-" + key)).Height(mgRowH).Radius(mgRowRadius).PaddingStart(7.5).PaddingEnd(8).AlignItems(ui.Center).Gap(2)
	hov := row.Hovered()
	if hov {
		row.Background(sbHoverFill(p))
	}
	row.Transition(colorFade(200 * time.Millisecond))
	row.Children(func() {
		hdr := ui.ButtonBase(c.Key("sb-bots-toggle-" + key)).Height(mgRowH).AlignItems(ui.Center).Justify(ui.Start).Gap(7).Grow(1).MinWidth(0).Label(title)
		if hdr.Clicked() {
			open = !open
			a.sbBotsSetOpen(key, open)
		}
		hdr.Children(func() {
			ui.Box(c).Size(18, 18).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ch := ui.Icon(c.Key("chev"), sbIChevronRight).Size(11, 11).TextColor(p.MutedForeground.Alpha(0.7))
				rot := float32(0)
				if open {
					rot = 90
				}
				ch.Rotate(ch.AnimateWith(sbChevKey{}, rot, sbProjChevDur, twEaseOut))
			})
			ui.Text(c, title).FontSize(sbProjHeaderFs).LineHeight(1.4).FontWeight(sbProjHeaderWeight()).TextColor(sbProjHeaderFg(p)).MaxLines(1).Ellipsis("…").Unselectable()
		})
		a.sbBotsAddButton(c, p, key, hov)
		if !manage {
			return
		}
		manageLabel := i18n.T("bots.sidebar.manage", "Manage")
		m := ui.ButtonBase(c.Key("sb-bots-manage")).Height(22).PaddingX(6).Radius(radiusMd).Shrink(0).AlignItems(ui.Center).Label(manageLabel)
		fg := p.MutedForeground
		if m.Hovered() {
			m.Background(p.Foreground.Alpha(0.06))
			fg = p.Foreground
		}
		if m.Clicked() {
			a.showSettings("bots", "")
		}
		m.Children(func() {
			ui.Text(c, manageLabel).FontSize(mgTextMenu).LineHeight(1.4).TextColor(fg).Unselectable()
		})
	})
	a.botsNewRoomPopover(c, p, row, key)
	return open
}

// sbBotsRow is a bot's or a room's row under its header, laid out as a
// chat under its project: inset past the guide rule, 28 tall, the open
// one in a chat's selected look, so their capsules share one left edge
// and size (Discord: WuSix).
func (a *App) sbBotsRow(c *ui.Context, p *theme.Palette, key, label string, active bool) ui.Element {
	var row ui.Element
	ui.Box(c.Key(key+"-box")).Padding(0, 0, 1, sbNavSubInset).Children(func() {
		ui.Box(c.Key("navsub")).Absolute().Left(sbNavSubRuleX).Top(0).Bottom(0).Width(1).Background(lineSoft(p)).PassThrough()
		row = ui.ButtonBase(c.Key(key)).FillWidth().Height(28).PaddingStart(8).PaddingEnd(8).Gap(7).AlignItems(ui.Center).Radius(mgNavSubRadius).Label(label)
		// The list's sliding pill lives in the projects' track, which
		// this row is outside of: the open one is filled as the pill
		// fills a chat under its project (projGlide's wash).
		switch {
		case active && glideOn():
			row.Background(mgNavHl(p))
		case active:
			sbOnLook(row, p)
		case row.Hovered():
			row.Background(sbHoverFill(p))
		}
		row.Transition(colorFade(rowDuration))
	})
	return row
}

// sbBotsRowText is a bot's or room's name at a chat title's size.
func sbBotsRowText(c *ui.Context, p *theme.Palette, s string, active bool) {
	fg := p.SidebarForeground
	if active {
		fg = p.SidebarAccFg
	}
	ui.Text(c, s).FontSize(mgText).LineHeight(1.4).FontWeight(sbRowWeight(active)).TextColor(fg).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
}

// sbBotsUIKey is settings.ui's {bots, rooms} → open, this computer's.
const sbBotsUIKey = "botsSidebarSections"

// sbBotsOpen is whether the group key is open: as last left, else open
// when it holds something of the user's (a bot of their own or a
// proposal; any room).
func (a *App) sbBotsOpen(key string) bool {
	if u, _ := a.rcRoot().settingsTree["ui"].(map[string]any); u != nil {
		if m, _ := u[sbBotsUIKey].(map[string]any); m != nil {
			if v, ok := m[key].(bool); ok {
				return v
			}
		}
	}
	if key == "rooms" {
		return len(a.bots.rooms) > 0
	}
	return a.botsHasExtras()
}

// sbBotsSetOpen keeps group key open or folded across launches.
func (a *App) sbBotsSetOpen(key string, open bool) {
	r := a.rcRoot()
	m := map[string]any{}
	if u, _ := r.settingsTree["ui"].(map[string]any); u != nil {
		if cur, _ := u[sbBotsUIKey].(map[string]any); cur != nil {
			for k, v := range cur {
				m[k] = v
			}
		}
	}
	m[key] = open
	r.sbSaveLocalUI(map[string]any{sbBotsUIKey: m})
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

// botRoomRoleSuffix labels a member's role in an old lead/roundtable room. A
// group chat has no roles, so its members show their names only.
func botRoomRoleSuffix(mode, role string) string {
	if mode == "group" {
		return ""
	}
	switch role {
	case "lead":
		return " · " + i18n.T("bots.room.roleLead", "Lead")
	case "reviewer":
		return " · " + i18n.T("bots.room.roleReviewer", "Rev")
	}
	return ""
}

// msgFoldsWhileLive: the message's live thinking stays folded until opened
// by hand. Settings → Chat "Auto-collapse reasoning" asks it of every turn;
// a bot's message in a room always does, since a relay where each bot thinks
// in turn laid every bot's thinking out one after another (yetone, room
// "all").
func (a *App) msgFoldsWhileLive(m *api.Message) bool {
	if truthy(a.settingAt("chat.autoCollapseReasoning")) {
		return true
	}
	var ba api.BotAuthorMeta
	return m != nil && m.Role() == "assistant" && m.Metadata.Get("botAuthor", &ba) && ba.Name != ""
}
