package app

import "encoding/json"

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
	}
	if json.Unmarshal([]byte(settingsJSON), &s) != nil {
		return
	}
	switch s.General.Theme {
	case "dark", "light", "system":
		a.themeSetting = s.General.Theme
	}
}

// The theme.Light and theme.Dark backgrounds.
const (
	gd1BgLight = "#ffffff"
	gd1BgDark  = "#282c34"
)

// WindowBackground is the main window's background before its view paints:
// the theme setting's, or the system appearance's.
func (a *App) WindowBackground() string {
	switch a.themeSetting {
	case "dark":
		return gd1BgDark
	case "light":
		return gd1BgLight
	}
	return "light-dark(" + gd1BgLight + ", " + gd1BgDark + ")"
}
