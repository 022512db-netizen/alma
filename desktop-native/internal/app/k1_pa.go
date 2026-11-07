package app

import "github.com/yetone/alma/desktop-native/internal/api"

// k1PaKeepDeleted is main.ts's promptAppShortcuts map outliving a delete:
// PromptAppsManager's delete only calls the API, never unregisterShortcut,
// so a deleted app's shortcut stays registered until restart, and pressing
// it opens the runner on an id that no longer loads (its error state).
// One deliberate difference: when another app now wants the same
// accelerator, origin's globalShortcut.register fails for it (the dead
// registration still holds the key) until restart; here the dead
// registration gives way so the live app gets its shortcut.
func k1PaKeepDeleted(apps []api.PalPromptApp, want map[string]string, id, acc string) bool {
	for _, app := range apps {
		if app.ID == id {
			return false // still listed: disabled or edited, the usual rules
		}
	}
	for other, wacc := range want {
		if other != id && wacc == acc {
			return false
		}
	}
	return true
}
