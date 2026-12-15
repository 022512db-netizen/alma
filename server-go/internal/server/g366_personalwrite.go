package server

import (
	"context"
	"log"
	"os"
)

// personalWriteIdle (G366): a personal write (settings, main, dispatch,
// send, a decision, a notification check, a webhook) while Node is idle
// with no state.json woke Node only for its start of the empty agent
// ("route personal"). Go attaches that agent as the lazy boot does for a
// state.json (personalAttachIdle): the route runs on it, and a setting
// that needs Node wakes it then (personalStateChanged).
// Kill switch ALMA_NODE_GEN_LAZY_PERSONALWRITE=1.
func (s *Server) personalWriteIdle(ctx context.Context) bool {
	if !s.idleFor("PERSONALWRITE") || !s.personalGoBoot() {
		return false
	}
	if _, err := os.Stat(personalStateFile()); !os.IsNotExist(err) {
		return false // a state.json is the boot's (personalAttachIdle)
	}
	a := s.Personal.AttachIdle(ctx, userConfigDir("personal"))
	if a == nil {
		return s.Personal.Started()
	}
	log.Printf("[GoLazy] personal agent attached in Go for a write (Node idle)")
	s.macNotifyAttach(a)
	s.personalCronAttach(ctx, a)
	return true
}
