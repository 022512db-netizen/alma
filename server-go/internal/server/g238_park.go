package server

// G238: parkNode is the one way to park the lazy Node child: Park, then
// hand back to Go what the wake gave Node and the bridge drop does not
// undo by itself. The threads hub and the ws channels rearm on the drop
// (G237); the hooks here are the rest, one per sticky handover.
// Nothing parks Node yet (the parker comes later).

import "log"

// parkNode parks the child and runs the rearm hooks; false when nothing
// was parked (not lazy, never woken, or stopped).
func (s *Server) parkNode(reason string) bool {
	if !s.lazy() || !s.Child.Park(reason) {
		return false
	}
	for _, h := range s.parkRearms() {
		h()
	}
	log.Printf("[GoLazy] Node parked (%s); Go holds the rest again", reason)
	return true
}

// parkRearms are the handovers a park undoes, in order.
func (s *Server) parkRearms() []func() {
	var hooks []func()
	if s.Personal != nil {
		hooks = append(hooks, s.Personal.Parked)
	}
	if s.Terminal != nil {
		hooks = append(hooks, s.Terminal.Parked)
	}
	if s.NativePower != nil {
		hooks = append(hooks, s.NativePower.Parked)
	}
	if s.activator != nil {
		hooks = append(hooks, s.activator.Parked)
	}
	return append(hooks, s.parkIdle()...) // G239
}
