package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Settings → Chat → New chats: the model and thinking depth every new chat
// starts with. Left at "Last used", a new chat keeps the last ones chosen,
// as before; set, it starts at these every time, whatever an earlier chat
// switched to (Discord: Kotori0629). A project's own defaults still win.

const (
	newChatModelPath  = "chat.newChatModel"
	newChatEffortPath = "chat.newChatReasoningEffort"
)

// newChatPref is chat.<key> from the settings, trimmed.
func (a *App) newChatPref(key string) string {
	if chat, ok := a.settingsTree["chat"].(map[string]any); ok {
		if v, ok := chat[key].(string); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// newChatModel is the fixed model for new chats, when set and offered.
func (a *App) newChatModel() string {
	if m := a.newChatPref("newChatModel"); a.modelUsable(m) {
		return m
	}
	return ""
}

// newChatEffort is the fixed thinking depth for new chats, when set.
func (a *App) newChatEffort() string {
	e := a.newChatPref("newChatReasoningEffort")
	for _, o := range cmpEffortOrder {
		if o == e {
			return e
		}
	}
	return ""
}

// newChatReset drops the new-chat box's own model and depth once a chat
// has started from it, so the next one starts at the fixed defaults again.
func (a *App) newChatReset() {
	if a.newChatModel() != "" {
		a.draftModel = ""
	}
	if a.newChatEffort() != "" {
		delete(a.cmp.effort, "")
	}
}

func (a *App) chatNewChats(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	last := T("settings.chat.newChats.lastUsed", "Last used")
	sGroup(c.Key("new-chats"), p, T("settings.groups.newChats", "New chats"), func() {
		opts := []selOpt{{"", last}}
		for _, x := range a.models {
			lbl := x.ID
			if x.Name != "" && x.Name != x.ID {
				lbl = x.Name
			}
			prov := x.ProviderName
			if prov == "" {
				prov = x.ProviderID
			}
			opts = append(opts, selOpt{x.ProviderID + ":" + x.ID, prov + " · " + lbl})
		}
		cur := s.str(newChatModelPath)
		a2Mark(c, p, "settings-chat-new-chat-model", sRowOf(c.Key("new-chat-model"), p, sRowSpec{
			title: T("settings.chat.newChats.model", "Model"), reset: s.resetFor(newChatModelPath),
			control: func() {
				if v, ok := s.rowSelect(c, p, "settings-chat-new-chat-model", cur, opts); ok {
					s.set(newChatModelPath, v)
				}
			}}))
		eopts := []selOpt{{"", last}}
		for _, e := range cmpEffortOrder {
			if e != "ultra" && e != "persistent" {
				eopts = append(eopts, selOpt{e, cmpEffortLabel[e]})
			}
		}
		ecur := s.str(newChatEffortPath)
		a2Mark(c, p, "settings-chat-new-chat-effort", sRowOf(c.Key("new-chat-effort"), p, sRowSpec{
			title: T("settings.chat.newChats.effort", "Thinking depth"), reset: s.resetFor(newChatEffortPath),
			control: func() {
				if v, ok := s.rowSelect(c, p, "settings-chat-new-chat-effort", ecur, eopts); ok {
					s.set(newChatEffortPath, v)
				}
			}}))
	})
}
