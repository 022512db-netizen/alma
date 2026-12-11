package server

// G239: what an idle launch starts once, until Node is first asked for,
// starts again when Node is parked (parkNode), as if the launch had been
// idle from the start:
//
//   - the scheduled sends and the loops: a Node that held them (it started
//     before Go decided) leaves them with no timer, so Go takes them back,
//     for the rest of the run as G208/G209 hold them; a later Node is told
//     (ALMA_GO_SCHEDSENDS / ALMA_GO_LOOPS). With the G49/G50 kill switches
//     Go's idle-only timer runs until the next wake, as at launch;
//   - the team member's socket to its host (G47), until the next wake;
//   - the background-resume handover (G28b): Go keeps the completions of
//     its shells again, and the next woken child is handed them.
//
// Kill switch ALMA_NODE_PARK_REARM=1 (G237).

import (
	"context"
	"os"
)

// parkIdle is parkRearms' part: the idle launch's one-shots, again.
func (s *Server) parkIdle() []func() {
	p := s.parkCtx.Load()
	if p == nil || os.Getenv("ALMA_NODE_PARK_REARM") == "1" {
		return nil
	}
	ctx := *p
	return []func(){
		func() { s.teamMemberIdle(ctx) },
		func() { s.teamHostIdle(ctx) }, // G283
		func() { s.parkSched(ctx) },
		func() { s.parkLoops(ctx) },
		func() { s.bgResumeHandover(ctx) },
		s.parkHeartbeat,             // G240
		func() { s.parkHerdr(ctx) }, // G241
	}
}

// parkSched: Go's own timer runs on; one Node held is Go's again.
func (s *Server) parkSched(ctx context.Context) {
	if s.schedOwned() {
		return
	}
	if s.schedOwnable() {
		s.schedOwner.CompareAndSwap(loopOwnerNode, loopOwnerNone)
	}
	s.scheduledSendIdle(ctx)
}

// parkLoops is parkSched for the loops.
func (s *Server) parkLoops(ctx context.Context) {
	if s.loopsOwned() {
		return
	}
	if s.loopsOwnable() {
		s.loopOwner.CompareAndSwap(loopOwnerNode, loopOwnerNone)
	}
	s.loopTimerIdle(ctx)
}
