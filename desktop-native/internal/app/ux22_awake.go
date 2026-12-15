package app

import "github.com/egoist/mygo"

// While a reply runs, the computer doesn't fall asleep from idleness: a long
// agent run left alone on a laptop otherwise stalls the moment the Mac
// sleeps, and the user comes back to half a turn (T3Code #34128). The
// display still sleeps, and a closed lid still sleeps; the hold ends as the
// last reply does.

// ux22KeepAwake holds the system awake until release; a test swaps it.
var ux22KeepAwake = func() (release func()) {
	if !mygo.App.IsReady() {
		return nil
	}
	return mygo.Power.KeepAwake("Alma's agents are working" /* as pmset -g assertions lists it */, false)
}

// ux22KeepAwakeOn is the saved general.keepAwakeWhileAgentsWork, default
// on (General → Behavior). The settings window writes a.settingsTree in
// an update, so turning it off lets go of a hold at once.
func (a *App) ux22KeepAwakeOn() bool {
	g, _ := a.settingsTree["general"].(map[string]any)
	v, ok := g["keepAwakeWhileAgentsWork"].(bool)
	return !ok || v
}

// ux22KeepAwakeForPhonesPath is Settings → Remote Access → Advanced → "Keep
// this computer awake for the phone", default off. On, the computer never
// sleeps from idleness while Alma runs (the display still does), so a phone
// reaching it through the relay finds it there: a Mac that sleeps drops the
// relay and only rejoins for a few seconds at each dark wake (Discord:
// Lifesign).
const ux22KeepAwakeForPhonesPath = "general.keepAwakeForPhones"

func (a *App) ux22KeepAwakeForPhones() bool {
	g, _ := a.settingsTree["general"].(map[string]any)
	v, _ := g["keepAwakeForPhones"].(bool)
	return v
}

// ux22AwakeSync takes or lets go of the hold to match the replies running
// (or the Remote Access setting). The main window's app alone holds it: a
// remote host's replies run on that host.
func (a *App) ux22AwakeSync() {
	if a.rc.parent != nil {
		return
	}
	want := ((len(a.generating) > 0 || a.msgSubHasAnyRunning()) && a.ux22KeepAwakeOn()) || a.ux22KeepAwakeForPhones()
	switch {
	case want && a.awakeRelease == nil:
		a.awakeRelease = ux22KeepAwake()
	case !want && a.awakeRelease != nil:
		a.awakeRelease()
		a.awakeRelease = nil
	}
}
