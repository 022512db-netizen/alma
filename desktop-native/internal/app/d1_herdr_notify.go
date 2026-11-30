package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// d1HerdrNotifyRows are GeneralSettings' herdr agent notification rows
// (ce7e9fa3): switches bound to general.herdrNotifications and
// general.notificationSound, both on by default.
func (s *settingsWindow) d1HerdrNotifyRows(c *ui.Context, p *theme.Palette) {
	T := i18n.T
	s.toggleRow(c, p, "settings-general-herdr-notifications", "general.herdrNotifications",
		T("herdr.notify.setting", "Notify when an agent asks or finishes"), "", false)
	s.toggleRow(c, p, "settings-general-notification-sound", "general.notificationSound",
		T("herdr.notify.sound", "Notification sound"), "", false)
	s.toggleRow(c, p, "settings-general-notifications-stay", "general.notificationsStay",
		T("herdr.notify.stay", "Keep notifications on screen"), "", false)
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

// d1NotificationsStay is the saved general.notificationsStay, default
// off: every notification card stays until it is clicked or closed,
// instead of leaving after 5s (Discord: Sloan).
func (a *App) d1NotificationsStay() bool {
	g, _ := a.settingsTree["general"].(map[string]any)
	v, _ := g["notificationsStay"].(bool)
	return v
}
