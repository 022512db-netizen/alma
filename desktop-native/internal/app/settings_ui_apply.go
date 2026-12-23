package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The User Interface settings the main window follows, as the renderer
// applies them to the document: ui.fontFamily as the window theme's
// font (the body's font-family) and ui.fontSize as the zoom against the
// 13px root (rem lengths scale with it).

// uiSSetting reads ui.<key> from the saved settings.
func (a *App) uiSSetting(key string) any {
	return a.uiLocal()[key]
}

// uiLocal is this computer's settings.ui: the backend's, or while there is
// none the row read at launch (Gd1LaunchTheme). A computer that is only a
// client never has one, and drew everything at the default size, font and
// colors whatever was set here (Discord: Kayphoon).
func (a *App) uiLocal() map[string]any {
	if a.settingsTree == nil {
		return a.launchUI
	}
	m, _ := a.settingsTree["ui"].(map[string]any)
	return m
}

// uiCodeFont returns the monospace font family for inline code and code blocks:
// ui.codeFontFamily when set, else the bundled theme.FontMono (Discord: aLezy).
func (a *App) uiCodeFont() string {
	if a != nil {
		if font, _ := a.uiSSetting("codeFontFamily").(string); font != "" {
			if name := strings.TrimSpace(uiSFontName(font)); name != "" {
				return name
			}
		}
	}
	return theme.FontMono
}

// uiSThemeCache keeps one copy of each base theme with the font set, so
// the theme handed to SetTheme stays the same pointer frame to frame.
type uiSThemeCache struct {
	base *ui.Theme
	font string
	t    *ui.Theme
}

var uiSThemes [2]uiSThemeCache

// uiSTheme returns t with ui.fontFamily as its font ("" keeps t's).
func (a *App) uiSTheme(t *ui.Theme) *ui.Theme {
	font, _ := a.uiSSetting("fontFamily").(string)
	font = uiSFontName(font)
	if font == "" || font == t.Font {
		return t
	}
	i := 0
	if t.Dark {
		i = 1
	}
	e := &uiSThemes[i]
	if e.t == nil || e.base != t || e.font != font {
		cp := *t
		cp.Font = font
		*e = uiSThemeCache{base: t, font: font, t: &cp}
	}
	return e.t
}

// uiSApply zooms the main window by ui.fontSize over the 13px default
// (UI_FONT_SIZE_MIN..MAX, 10 to 32) and the View menu's zoom.
func (a *App) uiSApply(c *ui.Context) {
	a.fa6ZoomShortcuts(c)
	size := float64(uiSFontSizeDefault)
	switch v := a.uiSSetting("fontSize").(type) {
	case float64:
		size = v
	case int:
		size = float64(v)
	}
	size = min(32, max(10, size))
	z := float32(size / uiSFontSizeDefault * fa6ZoomLevel()) // fa6_zoom.go: View menu zoom
	if c.Zoom() != z {
		c.SetZoom(z)
	}
}
