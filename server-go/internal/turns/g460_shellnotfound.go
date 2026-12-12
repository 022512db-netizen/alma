package turns

// G460: BashOutput and KillShell of a shell Go does not hold, while no
// Node process exists. Node's shellManager is then empty, so Node would
// answer "not found" (bashOutput.ts, after readGoShell found nothing
// here either) or {killed: false} (killShell.ts); waking Node for that
// answer was "go turn tool BashOutput". A shell from before a restart,
// or an id the model made up, is answered here.

import "github.com/yetone/alma/server-go/ai/jsjson"

// nodeHoldsNoShell: no Node process exists, so no shell is Node's.
func (t *turn) nodeHoldsNoShell() bool {
	return t.r != nil && t.r.NodeIdle != nil && t.r.NodeIdle()
}

// bashShellNotFound is bashOutput.ts's throw with Node's own (empty)
// list of shells.
func bashShellNotFound(id string) error {
	return &nativeToolError{Msg: "Background shell " + id + " not found. Recent shells:\n"}
}

// killShellNotFound is killShell.ts's answer for a shell no one holds.
func killShellNotFound(id string) *jsjson.Object {
	o := jsjson.NewObject()
	o.Set("shell_id", id)
	o.Set("killed", false)
	o.Set("signal", nil)
	return o
}
