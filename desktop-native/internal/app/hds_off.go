package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// general.herdrEnabled, Settings → General → Use Herdr (Discord: OverStep:
// a switch for people who never use Herdr). Off, the sidebar's toggle has
// no Herdr tab (Alma and Remote Desktop stay), ⌘⇧A stays on Alma, a Herdr
// route goes back to Alma's side, herdr's agents add nothing to the Dock
// badge, and the server does not start Herdr Core
// (server-go g23_herdrwatch.go, electron/herdr/index.ts).
//
// general.almaEnabled is the other way round (X: @MINGIEGIE1, "能支持把
// alma 隐藏只用 herdr 吗"). Off, the toggle has no Alma tab (Herdr and
// Remote Desktop stay), the window opens on Herdr, ⌘⇧A goes between Herdr
// and Remote Desktop, an Alma route (a menu, a notification, a deep link,
// Back) goes to Herdr's side, and Alma's threads add nothing to the Dock
// badge. The server runs as before: Herdr is served by it. Both are one
// choice in Settings (hdsMode), so the two are never off together; a
// settings file that has them so anyway keeps Alma.

// hdsHerdrOn is the setting, on unless it is false; a remote chat's is
// this computer's, as its toggle is.
func (a *App) hdsHerdrOn() bool {
	return a.rcRoot().settingAt("general.herdrEnabled") != false
}

// hdsAlmaOn is general.almaEnabled, on unless it is false, or Herdr is
// off as well.
func (a *App) hdsAlmaOn() bool {
	return a.rcRoot().settingAt("general.almaEnabled") != false || !a.hdsHerdrOn()
}

// hdsOnScreen: route is Remote Desktop's side, which stays.
func hdsOnScreen(route string) bool {
	_, _, screen := hdsRouteOf(route)
	return screen
}

// hdsAlmaRoute: route is one of Alma's side (a chat, a new chat, Team, a
// date page), which Herdr only sends to Herdr's.
func hdsAlmaRoute(route string) bool { return !herdr.IsAgentsPath(route) }

// The choices of Settings → General → Use.
const (
	hdsModeBoth  = "both"
	hdsModeAlma  = "alma"
	hdsModeHerdr = "herdr"
)

// hdsMode is the choice the two settings make.
func hdsMode(almaOn, herdrOn bool) string {
	switch {
	case !herdrOn:
		return hdsModeAlma
	case !almaOn:
		return hdsModeHerdr
	}
	return hdsModeBoth
}

// hdsModeSettings is what mode sets general.almaEnabled and
// general.herdrEnabled to.
func hdsModeSettings(mode string) (almaOn, herdrOn bool) {
	return mode != hdsModeHerdr, mode != hdsModeAlma
}

// hdsModeRow is Settings → General → Use: one choice of three rather than
// two switches, so Alma and Herdr are never both off.
func (a *App) hdsModeRow(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	cur := hdsMode(s.get("general.almaEnabled") != false, s.get("general.herdrEnabled") != false)
	var reset func()
	if !s.atDefault("general.almaEnabled") || !s.atDefault("general.herdrEnabled") {
		reset = func() {
			s.resetPath("general.almaEnabled")
			s.resetPath("general.herdrEnabled")
		}
	}
	a2Mark(c, p, "settings-general-herdr", sRowOf(c.Key("general.herdrEnabled"), p, sRowSpec{
		title: T("settings.general.use.title", "Use"),
		reset: reset,
		control: func() {
			if v, ok := s.rowSelect(c, p, "use-mode", cur, []selOpt{
				{hdsModeBoth, T("settings.general.use.both", "Alma and Herdr")},
				{hdsModeAlma, T("settings.general.use.almaOnly", "Alma only")},
				{hdsModeHerdr, T("settings.general.use.herdrOnly", "Herdr only")},
			}); ok && v != cur {
				almaOn, herdrOn := hdsModeSettings(v)
				s.set("general.almaEnabled", almaOn)
				s.set("general.herdrEnabled", herdrOn)
			}
		},
	}))
}
