package app

import (
	"encoding/json"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w7: plugin UI in the Settings window (origin src/settings.tsx mounts
// PluginInputBoxModal / PluginQuickPickModal / PluginConfirmModal and
// PluginNotificationListener; electron/plugins/context.ts
// getPluginUITargetWindow sends each request to the focused primary
// window, else the main window). A request that arrives while the
// Settings window has the focus opens there; one that was routed to a
// Settings window that has since closed falls back to the main window,
// so it is never left pending out of sight.

// w7PlTarget records, per modal, whether its current request went to the
// Settings window.
type w7PlTarget struct {
	input, pick, many, confirm bool
}

var (
	w7Pl w7PlTarget
	// w7PlBuildingSettings is set while SettingsView builds the overlays.
	w7PlBuildingSettings bool
	// w7SwFocusedHook stands in for the Settings window's focus in
	// headless tests (no mygo window there).
	w7SwFocusedHook func() bool
)

// w7SwToastStack is the Settings window's own sonner stack (its
// ThemedToaster), kept apart from the main window's.
type w7SwToastStack struct {
	toasts []*toastItem
	tick   time.Time
	hover  bool
}

var w7SwToasts w7SwToastStack

// w7SettingsAlive reports whether the Settings window is open.
func (a *App) w7SettingsAlive() bool { return a.settingsOpen }

// w7PlTargetSettings is getPluginUITargetWindow: the Settings window when
// it is open and has the focus.
func (a *App) w7PlTargetSettings() bool {
	if !a.w7SettingsAlive() {
		return false
	}
	if w7SwFocusedHook != nil {
		return w7SwFocusedHook()
	}
	return a.sw.win != nil && a.sw.win.IsFocused()
}

// w7PlRoute picks the window for a show frame from the plugin host, before
// brPlHandle opens the modal.
func (a *App) w7PlRoute(ev api.Event) {
	switch ev.Type {
	case "plugin_input_box_show":
		w7Pl.input = a.w7PlTargetSettings()
	case "plugin_quick_pick_show":
		var d struct {
			CanSelectMany bool `json:"canSelectMany"`
		}
		_ = json.Unmarshal(ev.Data, &d)
		if d.CanSelectMany {
			w7Pl.many = a.w7PlTargetSettings()
		} else {
			w7Pl.pick = a.w7PlTargetSettings()
		}
	case "plugin_confirm_dialog_show":
		w7Pl.confirm = a.w7PlTargetSettings()
	}
}

// w7PlHere reports whether the window being built shows a modal routed by
// target.
func (a *App) w7PlHere(target bool) bool {
	inSettings := target && a.w7SettingsAlive()
	return inSettings == w7PlBuildingSettings
}

// w7PlSettingsModalOpen reports a plugin modal open in the Settings
// window (its Escape closes the modal, not the window).
func (a *App) w7PlSettingsModalOpen() bool {
	if !a.w7SettingsAlive() {
		return false
	}
	return (w7Pl.input && qwPlInput.req != nil) || (w7Pl.pick && qwPlPick.req != nil) ||
		(w7Pl.many && f2PlPickMany.req != nil) || (w7Pl.confirm && qwPlConfirm.req != nil)
}

// w7SettingsPluginUI is the Settings window's share of the plugin UI: the
// modals routed to it and its toaster. SettingsView calls it last.
func (a *App) w7SettingsPluginUI(c *ui.Context, p *theme.Palette) {
	w7PlBuildingSettings = true
	a.qwPlOverlays(c, p)
	w7PlBuildingSettings = false
	a.w7SwToastSwap()
	a.toaster(c, p)
	a.w7SwToastSwap()
}

// w7SwToastSwap trades the main window's toast stack for the Settings
// window's (and back), so toaster and pushToast work on either.
func (a *App) w7SwToastSwap() {
	s := &w7SwToasts
	a.n4Swapped = !a.n4Swapped // n4_swtoast.go: the Settings stack is in a.toasts
	a.toasts, s.toasts = s.toasts, a.toasts
	a.toastTick, s.tick = s.tick, a.toastTick
	a.toastHover, s.hover = s.hover, a.toastHover
}

// w7PlNotifySettings is PluginNotificationListener in the Settings window:
// true when the notification went there.
func (a *App) w7PlNotifySettings(message, kind string, duration *time.Duration) bool {
	if !a.w7PlTargetSettings() {
		return false
	}
	a.w7SwToastSwap()
	defer a.w7SwToastSwap()
	a.pushToast(szPlToastKind(kind), message, "")
	switch {
	case duration == nil:
		a.toasts[0].left = 5 * time.Second
	case *duration == 0:
		a.toasts[0].left = time.Duration(math.MaxInt64 / 2)
	default:
		a.toasts[0].left = *duration
	}
	return true
}
