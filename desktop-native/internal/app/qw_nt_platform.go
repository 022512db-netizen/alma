package app

// Which notification host each platform gets, as origin's
// notifications-manager.ts picks it:
//
//   - macOS: the native addon (notifications-native-mac.ts), which stacks
//     up to MAX_VISIBLE (5) cards, each in its own panel, the rest queued.
//   - Windows: the BrowserWindow fallback (the addon's binding.gyp target
//     is none there): one panel showing one card (the manager's `active`),
//     the rest queued behind it with "Clear all" (NotificationsRoot.tsx).
//     It does not stack.
//   - Linux: the system notification daemon (notifications-linux.ts,
//     hdn_notify.go), unless ALMA_NATIVE_NOTIFICATIONS=0, which falls back
//     to the same one-card panel as Windows.
//   - ALMA_NATIVE_NOTIFICATIONS=0 on macOS too forces that fallback
//     (shouldUseNativePath), so one card.
//
// So on Windows and Linux the native app shows the panel origin shows
// there, which is the macOS card in a one-card stack.

// qwNtMaxVisibleFor is how many cards stack on goos.
func qwNtMaxVisibleFor(goos string, getenv func(string) string) int {
	if goos == "darwin" && getenv("ALMA_NATIVE_NOTIFICATIONS") != "0" {
		return 5 // MAX_VISIBLE
	}
	return 1 // the fallback panel's single active card
}
