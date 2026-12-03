package app

// general.herdrEnabled, Settings → General → Use Herdr (Discord: OverStep:
// a switch for people who never use Herdr). Off, the sidebar's toggle has
// no Herdr tab (Alma and Remote Desktop stay), ⌘⇧A stays on Alma, a Herdr
// route goes back to Alma's side, herdr's agents add nothing to the Dock
// badge, and the server does not start Herdr Core
// (server-go g23_herdrwatch.go, electron/herdr/index.ts).

// hdsHerdrOn is the setting, on unless it is false; a remote chat's is
// this computer's, as its toggle is.
func (a *App) hdsHerdrOn() bool {
	return a.rcRoot().settingAt("general.herdrEnabled") != false
}

// hdsOnScreen: route is Remote Desktop's side, which stays.
func hdsOnScreen(route string) bool {
	_, _, screen := hdsRouteOf(route)
	return screen
}
