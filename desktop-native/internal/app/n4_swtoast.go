package app

// n4: toasts raised by the Settings window show in the Settings window, as
// each Electron renderer has its own Toaster (settings.tsx ThemedToaster).
// A toast belongs to Settings when it is pushed while Settings is being
// built, or from an a.update callback while Settings is open and focused
// and neither the main window's build nor a thread event is running.
// Everything runs on the UI thread.

var n4Ctx struct {
	settings bool // SettingsView is building
	main     bool // the main View is building, or handleEvent runs
}

// n4ToastToSettings reports whether a toast pushed now goes to Settings.
func (a *App) n4ToastToSettings() bool {
	if !a.w7SettingsAlive() || a.n4Swapped {
		return false
	}
	if n4Ctx.settings {
		return true
	}
	return !n4Ctx.main && a.w7PlTargetSettings()
}

// n4PushSettingsToast pushes onto the Settings stack; true when it did.
func (a *App) n4PushSettingsToast(push func()) bool {
	if !a.n4ToastToSettings() {
		return false
	}
	a.w7SwToastSwap()
	push()
	a.w7SwToastSwap()
	return true
}
