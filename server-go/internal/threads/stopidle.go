package threads

// G181: a stop Go starts itself while Node is idle (the personal agent's
// stopRuns: host.stopGeneration). It is the stop_generation a client sends
// to Go's hub with Node idle (onLocalFrame), with no client: a send the
// idle driver prepares, a Node-less turn, or no generation at all (the
// reset path). Anything else (Node is or was up, a claimed send, a turn
// Node runs) returns false, and the caller asks Node as before.

import "context"

// StopIdle serves stopGeneration(threadID) in Go while Node is idle;
// false: not served (ask Node).
func (s *Service) StopIdle(threadID string) bool {
	if s == nil || threadID == "" || !s.local() {
		return false
	}
	if s.stopPrep(threadID) {
		return true
	}
	if s.nodeLessTurn(s.goTurnOf(threadID)) {
		return s.localStopTurn(threadID)
	}
	if !TurnEntryInGo() || s.ctl.Gen.Busy(threadID) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	return s.resetStop(ctx, threadID)
}
