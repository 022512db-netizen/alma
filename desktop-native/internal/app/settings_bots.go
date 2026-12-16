package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func init() { settingsPages["bots"] = (*App).settingsBots }

var botColorSwatches = []string{"#6366f1", "#10b981", "#f59e0b", "#ef4444", "#ec4899", "#06b6d4", "#8b5cf6", "#14b8a6"}

type botsSettingsState struct {
	stale bool
	busy  bool
	msg   string
	err   string

	// Selected bot for editing
	selectedBotID string
	loadedBotID   string
	editName      string
	editAvatar    string
	editColor     string
	editDesc      string
	editModel     string
	editBudget    string
	editEnabled   bool
	editProactive bool
	soulDraft     string
	soulLoading   bool

	// Create new bot form
	newName   string
	newAvatar string
	newDesc   string
	newModel  string

	// Group chat join form (manual external group + mode)
	groupMode       string
	manualPlatform  string
	manualTargetID  string
	manualGroupName string

	// Create room form
	roomTitle    string
	roomMode     string
	roomMaxTurns string
	roomBudget   string
	roomMembers  map[string]bool
}

func (st *botsSettingsState) ensureDefaults() {
	if st.groupMode == "" {
		st.groupMode = "on_mention"
	}
	if st.manualPlatform == "" {
		st.manualPlatform = "telegram"
	}
	if st.roomMode == "" {
		st.roomMode = "lead"
	}
	if st.roomMaxTurns == "" {
		st.roomMaxTurns = "8"
	}
	if st.roomMembers == nil {
		st.roomMembers = map[string]bool{"alma": true}
	}
}

func (a *App) botsSettingsSyncSelected(st *botsSettingsState) {
	if st.selectedBotID == "" && len(a.bots.bots) > 0 {
		st.selectedBotID = a.bots.bots[0].ID
	}
	b := a.botByID(st.selectedBotID)
	if b == nil {
		if len(a.bots.bots) > 0 {
			b = &a.bots.bots[0]
			st.selectedBotID = b.ID
		} else {
			return
		}
	}
	if st.loadedBotID == b.ID {
		return
	}
	st.loadedBotID = b.ID
	st.editName = b.Name
	if b.Avatar != nil {
		st.editAvatar = *b.Avatar
	} else {
		st.editAvatar = ""
	}
	st.editColor = b.Color
	st.editDesc = b.Description
	if b.Model != nil {
		st.editModel = *b.Model
	} else {
		st.editModel = ""
	}
	if b.DailyBudgetUsd != nil {
		st.editBudget = d6BudgetString(b.DailyBudgetUsd)
	} else {
		st.editBudget = ""
	}
	st.editEnabled = b.Enabled
	st.editProactive = b.Proactive
	st.soulDraft = b.Soul
	if a.client != nil {
		botID := b.ID
		st.soulLoading = true
		go func() {
			soul, err := a.client.GetBotSoul(a.ctx, botID)
			a.update(func() {
				if st.selectedBotID == botID {
					st.soulLoading = false
					if err == nil {
						st.soulDraft = soul
					}
				}
			})
		}()
	}
}

func (a *App) settingsBots(c *ui.Context, p *theme.Palette) {
	T := i18n.T
	st := pageState[botsSettingsState](&a.sw, "bots")
	st.ensureDefaults()
	page := ui.Column(c.Key("bots-page")).Gap(19.5)
	if g3Mounted(page) || st.stale || !a.bots.loaded {
		st.stale = false
		a.botsRefresh()
	}
	a.botsSettingsSyncSelected(st)

	modelOpts := []selOpt{{value: "", label: "Default model"}}
	for _, m := range a.models {
		lbl := m.Name
		if lbl == "" {
			lbl = m.ID
		}
		modelOpts = append(modelOpts, selOpt{value: m.ID, label: lbl})
	}

	page.Children(func() {
		// Status / feedback banner
		if st.err != "" {
			sCard(c.Key("bots-err"), p, func() {
				ui.Text(c, st.err).FontSize(textSm).LineHeight(lhSm).TextColor(p.Destructive)
			})
		} else if st.msg != "" {
			sCard(c.Key("bots-msg"), p, func() {
				ui.Text(c, st.msg).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
			})
		}

		// Card 1: Pending Bot Proposals
		if len(a.bots.proposals) > 0 {
			sCard(c.Key("bots-proposals"), p, func() {
				d6H3(c, p, T("settings.bots.proposals", "Pending bot proposals"))
				d6Divided(c, p, len(a.bots.proposals), func(i int, first bool) {
					prop := a.bots.proposals[i]
					row := ui.Row(c.Key("prop-"+prop.ID)).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Padding(8, 0)
					if !first {
						row.BorderWidth(1, 0, 0, 0).BorderColor(p.Border)
					}
					row.Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							d6Sm(c, p, fmt.Sprintf("%s %s", prop.Input.Avatar, prop.Input.Name))
							d6Xs(c, p, prop.Reason)
						})
						ui.Row(c).Gap(6).Shrink(0).Children(func() {
							pid := prop.ID
							if d6SmButton(c.Key("prop-ok-"+pid), p, btnPrimary, "Approve", st.busy).Clicked() {
								a.botsDecideProposal(st, pid, "approve")
							}
							if d6SmButton(c.Key("prop-no-"+pid), p, btnOutline, "Dismiss", st.busy).Clicked() {
								a.botsDecideProposal(st, pid, "deny")
							}
						})
					})
				})
			})
		}

		// Card 2: Personal Bots Roster + Create
		sCard(c.Key("bots-roster"), p, func() {
			ui.Column(c).Gap(3.25).Children(func() {
				sH3(c, p, T("settings.bots.heading", "Personal Bots"), 0)
				d6Xs(c, p, T("settings.bots.intro", "Each bot has its own SOUL.md personality, isolated memory, 1:1 DM thread, and can join collaborative Rooms or group chats."))
			})

			// Existing bots list
			d6Divided(c, p, len(a.bots.bots), func(i int, first bool) {
				b := a.bots.bots[i]
				sel := b.ID == st.selectedBotID
				row := ui.Row(c.Key("bot-row-"+b.ID)).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Padding(8, 6).Radius(radiusMd)
				if !first {
					row.BorderWidth(1, 0, 0, 0).BorderColor(p.Border)
				}
				if sel {
					row.Background(p.Accent.Alpha(.45))
				}
				row.Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Grow(1).MinWidth(0).Children(func() {
						ui.Box(c).Size(9, 9).Radius(999).Background(botAccentColor(b.Color, p.Primary)).Shrink(0)
						ui.Column(c).Grow(1).MinWidth(0).Gap(1.5).Children(func() {
							lbl := botLabel(b.Name, b.Avatar) + "  @" + b.Slug
							if b.IsDefault {
								lbl += "  (Default)"
							}
							if !b.Enabled {
								lbl += "  [Disabled]"
							}
							d6Sm(c, p, lbl)
							meta := b.Description
							if b.DailyBudgetUsd != nil {
								meta += fmt.Sprintf(" · Spent %s / %s", d6Money(b.SpentTodayUsd), d6Money(*b.DailyBudgetUsd))
							}
							if len(b.Groups) > 0 {
								meta += fmt.Sprintf(" · %d groups", len(b.Groups))
							}
							if strings.TrimSpace(meta) != "" {
								d6Xs(c, p, strings.TrimPrefix(meta, " · "))
							}
						})
					})
					ui.Row(c).Gap(6).Shrink(0).Children(func() {
						bid := b.ID
						if d6SmButton(c.Key("bot-dm-"+bid), p, btnOutline, "DM", false).Clicked() {
							a.openBotDM(bid)
						}
						editLabel := "Edit"
						if sel {
							editLabel = "Selected"
						}
						if d6SmButton(c.Key("bot-sel-"+bid), p, btnOutline, editLabel, sel).Clicked() {
							st.selectedBotID = bid
							st.loadedBotID = ""
						}
					})
				})
			})

			// Quick create from template
			if len(a.bots.templates) > 0 {
				ui.Column(c).Margin(13, 0, 0, 0).Gap(6).Children(func() {
					d6Xs(c, p, "Quick create from template:")
					ui.Row(c).Gap(6).Wrap().Children(func() {
						for _, tpl := range a.bots.templates {
							t := tpl
							if d6SmButton(c.Key("tpl-"+t.ID), p, btnOutline, "+ "+t.Avatar+" "+t.Name, st.busy).Clicked() {
								a.botsCreateFromTemplate(st, t.ID)
							}
						}
					})
				})
			}

			// Custom bot creation row
			ui.Column(c).Margin(13, 0, 0, 0).Gap(6.5).Padding(10, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
				d6H3(c, p, "Create custom bot")
				ui.Row(c).Gap(6.5).AlignItems(ui.Center).Wrap().Children(func() {
					g3ShellInput(c.Key("nb-avatar"), p, &st.newAvatar, "🤖").Width(44)
					g3ShellInput(c.Key("nb-name"), p, &st.newName, "Bot name (e.g. Designer)").Width(180)
					g3ShellInput(c.Key("nb-desc"), p, &st.newDesc, "Role / specialty").Grow(1).MinWidth(160)
					if d6SmButton(c.Key("nb-create"), p, btnPrimary, "Create Bot", st.busy || strings.TrimSpace(st.newName) == "").Clicked() {
						a.botsCreateCustom(st)
					}
				})
			})
		})

		// Card 3: Selected Bot Editor + SOUL.md + Group Chat Memberships
		if selBot := a.botByID(st.selectedBotID); selBot != nil {
			sCard(c.Key("bots-editor"), p, func() {
				ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Children(func() {
					d6H3(c, p, "Edit "+botLabel(selBot.Name, selBot.Avatar)+" (@"+selBot.Slug+")")
					ui.Row(c).Gap(6).Children(func() {
						if d6SmButton(c.Key("ed-dm"), p, btnOutline, "Open 1:1 DM", false).Clicked() {
							a.openBotDM(selBot.ID)
						}
						if !selBot.IsDefault {
							if d6SmButton(c.Key("ed-del"), p, btnOutline, "Delete Bot", st.busy).Clicked() {
								a.botsDelete(st, selBot.ID)
							}
						}
					})
				})

				ui.Column(c).Margin(10, 0, 0, 0).Gap(9).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
						g3ShellInput(c.Key("ed-avatar"), p, &st.editAvatar, "🤖").Width(48)
						g3ShellInput(c.Key("ed-name"), p, &st.editName, "Name").Width(170)
						g3ShellInput(c.Key("ed-desc"), p, &st.editDesc, "Description").Grow(1).MinWidth(180)
					})
					ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
						ui.Text(c, "Color:").FontSize(textXs).TextColor(p.MutedForeground)
						for _, sw := range botColorSwatches {
							col := sw
							btn := ui.ButtonBase(c.Key("sw-"+col)).Size(18, 18).Radius(999).Background(ui.Hex(col)).Label(col)
							if strings.EqualFold(st.editColor, col) {
								btn.Border(2, p.Foreground)
							}
							if btn.Clicked() {
								st.editColor = col
							}
						}
						ui.Text(c, "Model:").FontSize(textXs).TextColor(p.MutedForeground).Margin(0, 0, 0, 6)
						ui.Column(c).Width(180).Children(func() {
							if v, ok := a.sw.sSelect(c, p, "bot-model-"+selBot.ID, st.editModel, modelOpts); ok {
								st.editModel = v
							}
						})
						ui.Text(c, "Daily $:").FontSize(textXs).TextColor(p.MutedForeground)
						g3ShellInput(c.Key("ed-budget"), p, &st.editBudget, "No limit").Width(78)
					})

					if d6SwitchRow(c.Key("ed-enabled"), p, "Enabled", "Disabled bots do not answer mentions or join rooms.", st.editEnabled) {
						st.editEnabled = !st.editEnabled
					}
					if d6SwitchRow(c.Key("ed-proactive"), p, "Proactive", "Allow this bot to run scheduled check-ins and background tasks.", st.editProactive) {
						st.editProactive = !st.editProactive
					}

					ui.Row(c).Justify(ui.End).Children(func() {
						if d6SmButton(c.Key("ed-save"), p, btnPrimary, "Save Profile", st.busy).Clicked() {
							a.botsSaveProfile(st, selBot.ID)
						}
					})
				})

				// SOUL.md editor
				ui.Column(c).Margin(12, 0, 0, 0).Gap(6.5).Padding(10, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
						d6H3(c, p, "SOUL.md")
						d6Xs(c, p, selBot.SoulPath)
					})
					ui.Box(c).FillWidth().Radius(radiusMd).Border(1, p.Border).Background(p.Background).Padding(6, 8).Children(func() {
						ui.TextAreaBase(c.Key("ed-soul-"+selBot.ID), &st.soulDraft).Lines(5, 14).MinHeight(110).FillWidth().
							FontSize(textXs).TextColor(p.Foreground).Placeholder("Define this bot's persona, role, strengths, and boundaries…")
					})
					ui.Row(c).Justify(ui.End).Children(func() {
						if d6SmButton(c.Key("ed-soul-save"), p, btnPrimary, "Save SOUL.md", st.busy || st.soulLoading).Clicked() {
							a.botsSaveSoul(st, selBot.ID)
						}
					})
				})

				// Group Chat Memberships for this bot
				a.botsGroupSection(c, p, st, selBot)
			})
		}

		// Card 4: Collaborative Bot Rooms
		a.botsRoomsCard(c, p, st)
	})
}

func (a *App) botsGroupSection(c *ui.Context, p *theme.Palette, st *botsSettingsState, bot *api.BotProfile) {
	modeOpts := []selOpt{
		{value: "on_mention", label: "On @mention"},
		{value: "active", label: "Active (all messages)"},
		{value: "silent", label: "Silent (observe)"},
	}
	platOpts := []selOpt{
		{value: "telegram", label: "Telegram"},
		{value: "discord", label: "Discord"},
		{value: "feishu", label: "Feishu"},
		{value: "lark", label: "Lark"},
		{value: "weixin", label: "WeChat"},
	}

	ui.Column(c.Key("bot-groups-"+bot.ID)).Margin(12, 0, 0, 0).Gap(8).Padding(10, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				d6H3(c, p, "Group Chats (Team Channels & External Groups)")
				d6Xs(c, p, "Let this bot join Alma Team channels or Telegram/Discord/Feishu/Lark/WeChat groups.")
			})
			ui.Column(c).Width(145).Shrink(0).Children(func() {
				if v, ok := a.sw.sSelect(c, p, "grp-mode-"+bot.ID, st.groupMode, modeOpts); ok {
					st.groupMode = v
				}
			})
		})

		// Current memberships
		if len(bot.Groups) > 0 {
			for _, g := range bot.Groups {
				mem := g
				name := mem.TargetID
				if mem.TargetName != nil && *mem.TargetName != "" {
					name = *mem.TargetName
				}
				ui.Row(c.Key("gmem-"+mem.ID)).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).
					Padding(5, 8).Radius(radiusMd).Background(p.Muted.Alpha(.35)).Children(func() {
					d6Sm(c, p, fmt.Sprintf("[%s] %s · %s", mem.Platform, name, mem.Mode))
					if d6SmButton(c.Key("gleave-"+mem.ID), p, btnOutline, "Leave", st.busy).Clicked() {
						a.botsLeaveGroup(st, bot.ID, mem.ID)
					}
				})
			}
		} else {
			d6Xs(c, p, "Not joined to any group chats yet.")
		}

		// Discoverable targets (Team channels & known external groups)
		if len(a.bots.groupTargets) > 0 {
			joined := map[string]bool{}
			for _, g := range bot.Groups {
				joined[g.Platform+":"+g.TargetID] = true
			}
			ui.Column(c).Gap(4).Children(func() {
				d6Xs(c, p, "Available channels & groups:")
				ui.Row(c).Gap(6).Wrap().Children(func() {
					for _, t := range a.bots.groupTargets {
						tgt := t
						key := tgt.Platform + ":" + tgt.TargetID
						if joined[key] {
							continue
						}
						if d6SmButton(c.Key("gjoin-"+key), p, btnOutline, fmt.Sprintf("+ [%s] %s", tgt.Platform, tgt.TargetName), st.busy).Clicked() {
							a.botsJoinGroup(st, bot.ID, map[string]any{
								"targetKind": tgt.TargetKind,
								"platform":   tgt.Platform,
								"targetId":   tgt.TargetID,
								"targetName": tgt.TargetName,
								"mode":       st.groupMode,
							})
						}
					}
				})
			})
		}

		// Manual external group entry
		ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Column(c).Width(110).Children(func() {
				if v, ok := a.sw.sSelect(c, p, "grp-plat-"+bot.ID, st.manualPlatform, platOpts); ok {
					st.manualPlatform = v
				}
			})
			g3ShellInput(c.Key("grp-tid"), p, &st.manualTargetID, "External group chat ID").Width(170)
			g3ShellInput(c.Key("grp-tname"), p, &st.manualGroupName, "Label (optional)").Grow(1).MinWidth(110)
			if d6SmButton(c.Key("grp-add"), p, btnOutline, "Join Group", st.busy || strings.TrimSpace(st.manualTargetID) == "").Clicked() {
				a.botsJoinGroup(st, bot.ID, map[string]any{
					"targetKind": "external_group",
					"platform":   st.manualPlatform,
					"targetId":   strings.TrimSpace(st.manualTargetID),
					"targetName": strings.TrimSpace(st.manualGroupName),
					"mode":       st.groupMode,
				})
				st.manualTargetID = ""
				st.manualGroupName = ""
			}
		})
	})
}

func (a *App) botsRoomsCard(c *ui.Context, p *theme.Palette, st *botsSettingsState) {
	modeOpts := []selOpt{
		{value: "lead", label: "Lead-led"},
		{value: "roundtable", label: "Roundtable"},
		{value: "manual", label: "Manual (@mention only)"},
	}
	sCard(c.Key("bots-rooms"), p, func() {
		ui.Column(c).Gap(3.25).Children(func() {
			sH3(c, p, "Collaborative Bot Rooms", 0)
			d6Xs(c, p, "Shared group rooms where multiple bots plan goals, debate, and execute tasks in parallel.")
		})

		// Existing rooms
		if len(a.bots.rooms) > 0 {
			d6Divided(c, p, len(a.bots.rooms), func(i int, first bool) {
				r := a.bots.rooms[i]
				row := ui.Row(c.Key("room-row-"+r.ThreadID)).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Padding(8, 0)
				if !first {
					row.BorderWidth(1, 0, 0, 0).BorderColor(p.Border)
				}
				row.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						d6Sm(c, p, "# "+r.Title)
						var names []string
						for _, m := range r.Members {
							names = append(names, "@"+m.Slug)
						}
						sub := fmt.Sprintf("%s · %s", r.Mode, strings.Join(names, ", "))
						if r.Paused {
							sub += " · Paused"
						}
						d6Xs(c, p, sub)
					})
					ui.Row(c).Gap(6).Shrink(0).Children(func() {
						tid := r.ThreadID
						if d6SmButton(c.Key("room-open-"+tid), p, btnOutline, "Open", false).Clicked() {
							a.d6OpenThread(tid)
						}
						if d6SmButton(c.Key("room-del-"+tid), p, btnOutline, "Delete", st.busy).Clicked() {
							a.botsDeleteRoom(st, tid)
						}
					})
				})
			})
		} else {
			d6Xs(c, p, "No Bot Rooms yet.").Margin(8, 0, 0, 0)
		}

		// Create room form
		ui.Column(c).Margin(12, 0, 0, 0).Gap(8).Padding(10, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
			d6H3(c, p, "New Bot Room")
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				g3ShellInput(c.Key("nr-title"), p, &st.roomTitle, "Room title (e.g. Launch Squad)").Width(210)
				ui.Column(c).Width(155).Children(func() {
					if v, ok := a.sw.sSelect(c, p, "nr-mode", st.roomMode, modeOpts); ok {
						st.roomMode = v
					}
				})
				ui.Text(c, "Max turns:").FontSize(textXs).TextColor(p.MutedForeground)
				g3ShellInput(c.Key("nr-turns"), p, &st.roomMaxTurns, "8").Width(48)
				ui.Text(c, "Budget $:").FontSize(textXs).TextColor(p.MutedForeground)
				g3ShellInput(c.Key("nr-budget"), p, &st.roomBudget, "None").Width(68)
			})
			ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Members:").FontSize(textXs).TextColor(p.MutedForeground)
				for _, b := range a.bots.bots {
					if !b.Enabled {
						continue
					}
					bid := b.ID
					checked := st.roomMembers[bid]
					lbl := botLabel(b.Name, b.Avatar)
					if checked {
						lbl = "✓ " + lbl
					}
					v := btnOutline
					if checked {
						v = btnPrimary
					}
					if d6SmButton(c.Key("nr-mem-"+bid), p, v, lbl, false).Clicked() {
						st.roomMembers[bid] = !checked
					}
				}
			})
			ui.Row(c).Justify(ui.End).Children(func() {
				if d6SmButton(c.Key("nr-create"), p, btnPrimary, "Create Room", st.busy || strings.TrimSpace(st.roomTitle) == "").Clicked() {
					a.botsCreateRoom(st)
				}
			})
		})
	})
}

func (a *App) botsCreateFromTemplate(st *botsSettingsState, templateID string) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		b, err := a.client.CreateBotFromTemplate(a.ctx, templateID)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.selectedBotID = b.ID
			st.loadedBotID = ""
			st.msg = "Created bot " + b.Name
			a.botsRefresh()
		})
	}()
}

func (a *App) botsCreateCustom(st *botsSettingsState) {
	if a.client == nil {
		return
	}
	body := map[string]any{
		"name":        strings.TrimSpace(st.newName),
		"avatar":      strings.TrimSpace(st.newAvatar),
		"description": strings.TrimSpace(st.newDesc),
	}
	if strings.TrimSpace(st.newModel) != "" {
		body["model"] = strings.TrimSpace(st.newModel)
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		b, err := a.client.CreateBot(a.ctx, body)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.newName, st.newAvatar, st.newDesc = "", "", ""
			st.selectedBotID = b.ID
			st.loadedBotID = ""
			st.msg = "Created bot " + b.Name
			a.botsRefresh()
		})
	}()
}

func (a *App) botsSaveProfile(st *botsSettingsState, botID string) {
	if a.client == nil {
		return
	}
	patch := map[string]any{
		"name":        strings.TrimSpace(st.editName),
		"avatar":      strings.TrimSpace(st.editAvatar),
		"color":       strings.TrimSpace(st.editColor),
		"description": strings.TrimSpace(st.editDesc),
		"enabled":     st.editEnabled,
		"proactive":   st.editProactive,
	}
	if strings.TrimSpace(st.editModel) == "" {
		patch["model"] = nil
	} else {
		patch["model"] = strings.TrimSpace(st.editModel)
	}
	if strings.TrimSpace(st.editBudget) == "" {
		patch["dailyBudgetUsd"] = nil
	} else if v, err := strconv.ParseFloat(strings.TrimSpace(st.editBudget), 64); err == nil && v >= 0 {
		patch["dailyBudgetUsd"] = v
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		_, err := a.client.UpdateBot(a.ctx, botID, patch)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.msg = "Saved bot profile"
			st.loadedBotID = ""
			a.botsRefresh()
		})
	}()
}

func (a *App) botsSaveSoul(st *botsSettingsState, botID string) {
	if a.client == nil {
		return
	}
	content := st.soulDraft
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		err := a.client.UpdateBotSoul(a.ctx, botID, content)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.msg = "Saved SOUL.md"
			a.botsRefresh()
		})
	}()
}

func (a *App) botsDelete(st *botsSettingsState, botID string) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		err := a.client.DeleteBot(a.ctx, botID)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.selectedBotID = ""
			st.loadedBotID = ""
			st.msg = "Deleted bot"
			a.botsRefresh()
		})
	}()
}

func (a *App) botsDecideProposal(st *botsSettingsState, proposalID, decision string) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		err := a.client.DecideBotProposal(a.ctx, proposalID, decision)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.msg = "Proposal " + decision + "d"
			a.botsRefresh()
		})
	}()
}

func (a *App) botsJoinGroup(st *botsSettingsState, botID string, body map[string]any) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		_, err := a.client.JoinBotGroup(a.ctx, botID, body)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.msg = "Bot joined group chat"
			a.botsRefresh()
		})
	}()
}

func (a *App) botsLeaveGroup(st *botsSettingsState, botID, membershipID string) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		err := a.client.LeaveBotGroup(a.ctx, botID, membershipID)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.msg = "Bot left group chat"
			a.botsRefresh()
		})
	}()
}

func (a *App) botsCreateRoom(st *botsSettingsState) {
	if a.client == nil {
		return
	}
	var members []string
	for id, on := range st.roomMembers {
		if on {
			members = append(members, id)
		}
	}
	if len(members) == 0 {
		st.err = "Pick at least one bot member"
		return
	}
	body := map[string]any{
		"title":        strings.TrimSpace(st.roomTitle),
		"mode":         st.roomMode,
		"memberBotIds": members,
	}
	if n, err := strconv.Atoi(strings.TrimSpace(st.roomMaxTurns)); err == nil && n > 0 {
		body["maxConsecutiveTurns"] = n
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(st.roomBudget), 64); err == nil && v >= 0 {
		body["budgetUsd"] = v
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		room, err := a.client.CreateRoom(a.ctx, body)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.roomTitle = ""
			a.fetchThreads()
			a.botsRefresh()
			a.d6OpenThread(room.ThreadID)
		})
	}()
}

func (a *App) botsDeleteRoom(st *botsSettingsState, threadID string) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		err := a.client.DeleteRoom(a.ctx, threadID, false)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.msg = "Deleted room"
			a.botsRefresh()
		})
	}()
}
