package app

import (
	"encoding/json"
	"fmt"
)

// Gd1LaunchTheme takes general.theme from the settings row read before the
// first window (Gd1Prefetch), so the window opens in Alma's theme. Until
// now it waited for the backend's settings: the window's background and
// first frames followed the system appearance, and a dark theme on a
// light-mode Windows flashed white for a second at launch.
func (a *App) Gd1LaunchTheme(settingsJSON string) {
	if settingsJSON == "" {
		return
	}
	var s struct {
		General struct {
			Theme string `json:"theme"`
		} `json:"general"`
		ThemeConfig map[string]any `json:"themeConfig"`
	}
	if json.Unmarshal([]byte(settingsJSON), &s) != nil {
		return
	}
	switch s.General.Theme {
	case "dark", "light", "system":
		a.themeSetting = s.General.Theme
	}
	// The color theme too, so a window in Dracula doesn't open in One Dark
	// and turn a moment later.
	a.launchTC = s.ThemeConfig
}

// The theme.Light and theme.Dark backgrounds.
const (
	gd1BgLight = "#ffffff"
	gd1BgDark  = "#1d1e21"
)

// WindowBackground is the main window's background before its view paints:
// the theme setting's, or the system appearance's.
func (a *App) WindowBackground() string {
	light, dark := a.gd1Bg(false, gd1BgLight), a.gd1Bg(true, gd1BgDark)
	switch a.themeSetting {
	case "dark":
		return dark
	case "light":
		return light
	}
	return "light-dark(" + light + ", " + dark + ")"
}

// gd1Bg is the background of the built-in color theme picked for the
// mode, or def.
func (a *App) gd1Bg(dark bool, def string) string {
	if a.settingsTree == nil && a.launchTC == nil {
		return def
	}
	pal, _ := a.tcPalette(dark)
	if pal == nil {
		return def
	}
	c := pal.Background
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}
