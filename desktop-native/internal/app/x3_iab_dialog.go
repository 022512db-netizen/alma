package app

import (
	"sync"

	"github.com/egoist/mygo"
)

// `dialog stop` with a dialog still open: origin's dialogStop
// (electron/tools/iabManager.ts:1395-1411) only drops its CDP listener and
// never answers the dialog, so the page stays blocked on it and a later
// `dialog accept|dismiss` (which watches again) still answers it through
// Page.handleJavaScriptDialog. The native session holds the dialog the
// same way: stop keeps it here, a later accept/dismiss answers it, and
// `dialog get` of the new session reports none, as origin's new session
// has no pending one.

var x3DlgHeld = struct {
	sync.Mutex
	m map[string]*mygo.ScriptDialog // tab id
}{m: map[string]*mygo.ScriptDialog{}}

// x3DlgHold keeps the open dialog of a stopped session (br_iab_dialog.go
// brIabDialogNative "stop").
func x3DlgHold(tabID string, d *mygo.ScriptDialog) {
	if d == nil {
		return
	}
	x3DlgHeld.Lock()
	old := x3DlgHeld.m[tabID]
	x3DlgHeld.m[tabID] = d
	x3DlgHeld.Unlock()
	if old != nil && old != d {
		old.Answer(false, "") // superseded: the page went on past it
	}
}

// x3DlgTakeHeld is the stopped session's dialog, for accept/dismiss with
// nothing pending in the current session.
func x3DlgTakeHeld(tabID string) *mygo.ScriptDialog {
	x3DlgHeld.Lock()
	defer x3DlgHeld.Unlock()
	d := x3DlgHeld.m[tabID]
	delete(x3DlgHeld.m, tabID)
	return d
}
