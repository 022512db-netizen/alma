package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// d1HerdrNotifyCard is GeneralSettings' "herdr agent notifications" card
// (ce7e9fa3): a switch bound to general.herdrNotifications, on by default.
func (s *settingsWindow) d1HerdrNotifyCard(c *ui.Context, p *theme.Palette) {
	T := i18n.T
	a2Card("settings-general-herdr-notifications", c.Key("herdr-notifications"), p, func() { // a2_anchor.go
		sH3(c, p, T("herdr.notify.settingTitle", "Notifications"), 13)
		s.switchRow(c, p, "general.notificationSound",
			T("herdr.notify.sound", "Notification sound"),
			T("herdr.notify.soundDesc", "Play a chime when a notification appears."))
		s.switchRow(c, p, "general.herdrNotifications",
			T("herdr.notify.setting", "Notify when an agent asks or finishes"),
			T("herdr.notify.settingDesc", "Show a desktop notification when a herdr agent needs your input or finishes a turn. Turn off if your agent (for example Claude Code) already notifies you."))
	})
}

// d1HerdrNotificationsEnabled is herdrNotificationsEnabled: the saved
// general.herdrNotifications, default on. The settings window writes
// a.settingsTree on save, so every window obeys it at once.
func (a *App) d1HerdrNotificationsEnabled() bool {
	g, _ := a.settingsTree["general"].(map[string]any)
	if g == nil {
		return true
	}
	v, ok := g["herdrNotifications"].(bool)
	return !ok || v
}

// d1NotificationSoundEnabled is the saved general.notificationSound,
// default on: the chime a notification card plays as it appears.
func (a *App) d1NotificationSoundEnabled() bool {
	g, _ := a.settingsTree["general"].(map[string]any)
	if g == nil {
		return true
	}
	v, ok := g["notificationSound"].(bool)
	return !ok || v
}
