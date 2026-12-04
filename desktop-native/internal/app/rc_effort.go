package app

import "slices"

// A new chat starts at its computer's own reasoning effort. This computer
// keeps its last choice in native-composer.json and publishes it as
// settings.ui.lastReasoningEffort; a remote chat starts at the level its
// host published, not this computer's (Discord: Alex). A level picked in a
// remote chat stays with that chat: it moves neither this computer's
// default nor the host's.

const cmpEffortUIKey = "lastReasoningEffort"

func cmpValidEffort(e string) bool { return slices.Contains(cmpEffortOrder, e) }

// cmpPublishEffort writes this computer's last effort into its own
// server's settings.ui when the server holds another one.
func (a *App) cmpPublishEffort() {
	if a.rcRemote() || a.client == nil {
		return
	}
	if !a.cmp.prefsRead {
		a.cmpReadPrefs()
	}
	e := a.cmp.lastEffort
	if !cmpValidEffort(e) {
		return
	}
	if ui, _ := a.settingsTree["ui"].(map[string]any); ui != nil {
		if v, _ := ui[cmpEffortUIKey].(string); v == e {
			return
		}
	}
	cl := a.client
	go func() { _ = cl.UpdateSettings(a.ctx, map[string]any{"ui": map[string]any{cmpEffortUIKey: e}}) }()
}

// rcTakeHostEffort is a remote chat's start level: the one its host
// published (an older host publishes none, and this computer's stays).
func (a *App) rcTakeHostEffort(hostUI map[string]any) {
	e, _ := hostUI[cmpEffortUIKey].(string)
	if !cmpValidEffort(e) {
		return
	}
	a.rc.hostEffort = e
	if a.cmp.prefsRead {
		a.cmp.lastEffort = e
	}
}
