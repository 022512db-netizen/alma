package app

import "github.com/egoist/mygo"

// fa6ThemeSource is the appearance last given to mygo.Theme.
var fa6ThemeSource mygo.ThemeSource

// fa6SyncThemeSource gives the theme setting to the native appearance, as
// origin's nativeTheme.themeSource = settings.general.theme: window chrome,
// native menus, dialogs and the title bar follow a forced light or dark
// theme, not only the content. palette calls it on every frame; it acts on
// a change only.
func (a *App) fa6SyncThemeSource() {
	src := mygo.ThemeSystem
	if dark, forced := themeForced(a.themeSetting); forced {
		src = mygo.ThemeLight
		if dark {
			src = mygo.ThemeDark
		}
	}
	if src == fa6ThemeSource {
		return
	}
	fa6ThemeSource = src
	go mygo.Theme.SetSource(src) // onMain: not inside this frame
}
