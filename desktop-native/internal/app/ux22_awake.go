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

// ux22AwakeSync takes or lets go of the hold to match the replies running.
// The main window's app alone holds it: a remote host's replies run on
// that host.
func (a *App) ux22AwakeSync() {
	if a.rc.parent != nil {
		return
	}
	want := len(a.generating) > 0
	switch {
	case want && a.awakeRelease == nil:
		a.awakeRelease = ux22KeepAwake()
	case !want && a.awakeRelease != nil:
		a.awakeRelease()
		a.awakeRelease = nil
	}
}
