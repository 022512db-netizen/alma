package app

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// botsState holds the multi-bot roster, collaborative Bot Rooms, pending
// proposals, discoverable group targets, and live speaking-bot state.
type botsState struct {
	bots             []api.BotProfile
	proposals        []api.BotProposal
	templates        []api.BotTemplate
	rooms            []api.BotRoom
	groupTargets     []api.GroupTarget
	groupMemberships []api.BotGroupMembership

	loaded   bool
	loading  bool
	dirty    bool
	loadedAt time.Time

	speaking          map[string]*api.BotAuthorMeta // threadId -> currently generating bot
	sidebarOpen       bool
	sidebarTouched    bool
	goalCollapsed     map[string]bool
	roomMemberAddOpen string
}

func (a *App) botsEnsureMaps() {
	if a.bots.speaking == nil {
		a.bots.speaking = map[string]*api.BotAuthorMeta{}
	}
	if a.bots.goalCollapsed == nil {
		a.bots.goalCollapsed = map[string]bool{}
	}
}

// botsRefresh reloads bots, proposals, rooms, templates, and group targets.
func (a *App) botsRefresh() {
	client := a.client
	if client == nil || a.bots.loading {
		return
	}
	a.bots.loading = true
	a.bots.dirty = false
	go func() {
		botsRes, botsErr := client.ListBots(a.ctx, true)
		rooms, roomsErr := client.ListRooms(a.ctx)
		templates, _ := client.ListBotTemplates(a.ctx)
		groupsRes, _ := client.ListGroupTargets(a.ctx)
		a.update(func() {
			a.bots.loading = false
			a.bots.loaded = true
			a.bots.loadedAt = time.Now()
			if botsErr == nil && botsRes != nil {
				a.bots.bots = botsRes.Bots
				a.bots.proposals = botsRes.Proposals
			}
			if roomsErr == nil {
				a.bots.rooms = rooms
			}
			if templates != nil {
				a.bots.templates = templates
			}
			if groupsRes != nil {
				a.bots.groupTargets = groupsRes.Targets
				a.bots.groupMemberships = groupsRes.Memberships
			}
			if !a.bots.sidebarTouched && (a.botsHasExtras()) {
				a.bots.sidebarOpen = true
			}
		})
	}()
}

// botsHasExtras reports whether the user has custom bots, rooms, or proposals.
func (a *App) botsHasExtras() bool {
	if len(a.bots.rooms) > 0 || len(a.bots.proposals) > 0 {
		return true
	}
	for i := range a.bots.bots {
		if !a.bots.bots[i].IsDefault {
			return true
		}
	}
	return false
}

// botsOnEvent handles multi-bot & room WebSocket broadcasts.
func (a *App) botsOnEvent(ev api.Event) {
	a.botsEnsureMaps()
	switch ev.Type {
	case "bot_state_changed", "room_state_changed":
		a.bots.dirty = true
		a.botsRefresh()
		if st, ok := a.sw.pages["bots"].(*botsSettingsState); ok {
			st.stale = true
		}
	case "thread_generating":
		var d struct {
			ID           string             `json:"id"`
			IsGenerating bool               `json:"isGenerating"`
			BotAuthor    *api.BotAuthorMeta `json:"botAuthor"`
		}
		if json.Unmarshal(ev.Data, &d) == nil && d.ID != "" {
			if d.IsGenerating && d.BotAuthor != nil && d.BotAuthor.Name != "" {
				a.bots.speaking[d.ID] = d.BotAuthor
			} else if !d.IsGenerating {
				delete(a.bots.speaking, d.ID)
			}
		}
	}
}

func (a *App) botRoomFor(threadID string) *api.BotRoom {
	if threadID == "" {
		return nil
	}
	for i := range a.bots.rooms {
		if a.bots.rooms[i].ThreadID == threadID {
			return &a.bots.rooms[i]
		}
	}
	return nil
}

func (a *App) botByID(id string) *api.BotProfile {
	for i := range a.bots.bots {
		if a.bots.bots[i].ID == id {
			return &a.bots.bots[i]
		}
	}
	return nil
}

func (a *App) openBotDM(botID string) {
	client := a.client
	if client == nil || botID == "" {
		return
	}
	go func() {
		tid, err := client.OpenBotDM(a.ctx, botID)
		a.update(func() {
			if err != nil {
				a.showError(i18n.T("bots.errOpenDM", "Couldn't open bot DM: {{error}}", "error", err.Error()))
				return
			}
			a.fetchThreads()
			a.botsRefresh()
			a.closeSettings()
			a.navigate(tid)
			a.menusShowWindow()
		})
	}()
}

// botAccentColor safely parses a bot hex color, falling back when invalid.
func botAccentColor(hex string, fallback ui.Color) ui.Color {
	s := strings.TrimSpace(hex)
	if len(s) == 7 && s[0] == '#' {
		for i := 1; i < 7; i++ {
			ch := s[i]
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
				return fallback
			}
		}
		return ui.Hex(s)
	}
	return fallback
}

func botLabel(name string, avatar *string) string {
	if avatar != nil && strings.TrimSpace(*avatar) != "" {
		return strings.TrimSpace(*avatar) + " " + name
	}
	return name
}

func botNextRoomMode(mode string) string {
	switch mode {
	case "lead":
		return "roundtable"
	case "roundtable":
		return "manual"
	default:
		return "lead"
	}
}
