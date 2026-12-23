package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// A bot's 1:1 DM can be read as any other chat: ui.botDMChatView, default
// off (the bubbles), puts every DM, Alma's main conversation among them, in
// the chat list, with its type, tool steps and message rail. Switched in
// Settings → User Interface → Advanced, or in the menu of the bot's row and
// of Alma's card (Discord: Taichi94). Rooms keep the bubbles: several
// senders are told apart there by side and avatar.
const (
	botDMChatViewKey  = "botDMChatView"
	botDMChatViewPath = "ui." + botDMChatViewKey
)

// botDMChatView is whether bot DMs draw as ordinary chats. The choice is
// this window's, for a remote computer's DMs too.
func (a *App) botDMChatView() bool {
	return truthy(a.rcRoot().settingAt(botDMChatViewPath))
}

func (a *App) botDMSetChatView(on bool) {
	r := a.rcRoot()
	r.sbSaveLocalUI(map[string]any{botDMChatViewKey: on})
	if r.win != nil {
		r.win.Invalidate()
	}
}

// botDMViewLabel names the other view, the one a click switches to.
func (a *App) botDMViewLabel() (string, *ui.SVG) {
	if a.botDMChatView() {
		return i18n.T("bots.sidebar.viewBubbles", "Show DMs as Bubbles"), luMessageSquare
	}
	return i18n.T("bots.sidebar.viewChat", "Show DMs in the Chat View"), luList
}
