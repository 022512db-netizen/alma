package app

// layoutReset.ts and hooks/useResetLayout.ts: "Reset Layout" puts the two
// draggable dividers (the thread sidebar on the left, the artifact sidebar
// on the right) back to their default widths with ONE settings write (two
// writers each saving {...settings.ui} would race and lose a field), and
// tells every layout owner in this window to snap its live width back too
// (LAYOUT_RESET_EVENT), including state that is not persisted, such as the
// file explorer sub-panel width.
//
// The Settings window's Reset button (settings_ui.go) only writes the
// settings, as Electron's separate settings BrowserWindow does: the main
// window's widths follow settings.ui.

// cvLayoutDefaults is LAYOUT_DEFAULT_WIDTHS: UI_SIDEBAR_WIDTH_DEFAULT and
// ARTIFACT_PANEL_DEFAULTS.defaultWidth.
var cvLayoutDefaults = struct{ sidebar, artifactPanel float64 }{256, 420}

// cvOnLayoutReset is onLayoutReset: fn runs on every reset request from
// this window, with the default widths. It returns the unsubscribe. The
// subscribers are per window (z5_layoutreset.go).
func (a *App) cvOnLayoutReset(fn func(sidebar, artifactPanel float32)) func() {
	return a.z5OnLayoutReset(fn)
}

// cvResetLayoutUI is resetLayoutUiSettings: settings.ui with both divider
// widths at their defaults.
func cvResetLayoutUI(uiS map[string]any) map[string]any {
	next := make(map[string]any, len(uiS)+2)
	for k, v := range uiS {
		next[k] = v
	}
	next["sidebarWidth"], next["artifactPanelWidth"] = cvLayoutDefaults.sidebar, cvLayoutDefaults.artifactPanel
	return next
}

// cvLayoutAtDefaults is isLayoutAtDefaults.
func cvLayoutAtDefaults(uiS map[string]any) bool {
	if uiS == nil {
		return true
	}
	sw, _ := uiS["sidebarWidth"].(float64)
	aw, ok := uiS["artifactPanelWidth"].(float64)
	if !ok {
		aw = cvLayoutDefaults.artifactPanel
	}
	return sw == cvLayoutDefaults.sidebar && aw == cvLayoutDefaults.artifactPanel
}

// cvResetLayout is useResetLayout's action (the command palette's Reset
// Layout): one settings write of both widths, then requestLayoutReset.
func (a *App) cvResetLayout() {
	if a.settingsTree != nil {
		uiS, _ := a.settingsTree["ui"].(map[string]any)
		next := cvResetLayoutUI(uiS)
		a.settingsTree["ui"] = next
		if c := a.client; c != nil {
			go func() {
				if err := c.UpdateSettings(a.ctx, map[string]any{"ui": next}); err != nil {
					a.update(func() { a.showError(err.Error()) })
				}
			}()
		}
	}
	a.cvRequestLayoutReset()
}

// cvRequestLayoutReset is requestLayoutReset: every layout owner in this
// window returns to its default geometry.
func (a *App) cvRequestLayoutReset() {
	a.sidebarWidth = float32(cvLayoutDefaults.sidebar)
	a.z5LayoutResetFire(float32(cvLayoutDefaults.sidebar), float32(cvLayoutDefaults.artifactPanel))
	if a.win != nil {
		a.win.Invalidate()
	}
}
