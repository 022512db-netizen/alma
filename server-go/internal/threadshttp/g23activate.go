package threadshttp

// G23: POST /api/threads/:id/activate while the lazy Node child is idle.
// Node's activateThreadEffects sets the plugin manager's active thread and
// fires the thread.activated hook (with the thread's usage sums and the
// model's pricing). An idle child has no enabled plugin (ActivateIdle,
// server.go), so the hook reaches nobody and the active thread is the only
// state it leaves: Go keeps it, and hands it to Node once the child is up
// (ResyncActive, threads-rt `set-active`, which sets it without the hook), so
// a plugin enabled later reads the thread the user has open, as it would
// have. Kill switch ALMA_NODE_GEN_LAZY_ACTIVATE=1.

import (
	"context"
	"log"
	"os"
	"sync"
)

// activeState is the thread activated in Go and not yet handed to Node.
type activeState struct {
	mu     sync.Mutex
	id     string
	owed   bool // id is Node's to learn
	synced bool // a child has been up: later activations are Node's
}

// activateInGo records the activation of an existing thread while Node is
// idle; false = Node activates it (and what Go kept is stale).
func (s *Service) activateInGo(ctx context.Context, id string) bool {
	idle := s.ActivateIdle != nil && os.Getenv("ALMA_NODE_GEN_LAZY_ACTIVATE") != "1" && s.ActivateIdle(ctx)
	s.active.mu.Lock()
	defer s.active.mu.Unlock()
	if idle && !s.active.synced {
		s.active.id, s.active.owed = id, true
		log.Printf("[threads-g23] activate thread %s in Go (Node idle, no plugin)", id)
		return true
	}
	// Held until here: a hand-over in flight (ResyncActive) lands first.
	// G238b: the thread is kept, Node's to activate, for a park to hand on.
	s.active.id, s.active.owed = id, false
	return false
}

// Parked (G238b): the lazy Node child was parked and its active thread
// went with it. Activations are Go's again while the child is idle, and
// the next healthy child is handed the last thread activated (set-active),
// whoever activated it. Kill switch ALMA_NODE_PARK_REARM=1.
func (s *Service) Parked() {
	if os.Getenv("ALMA_NODE_PARK_REARM") == "1" {
		return
	}
	s.active.mu.Lock()
	defer s.active.mu.Unlock()
	s.active.synced = false
	s.active.owed = s.active.id != ""
}

// ResyncActive hands Node the thread activated while it was idle; server.go
// runs it each time a child becomes healthy.
func (s *Service) ResyncActive(ctx context.Context) {
	s.active.mu.Lock()
	defer s.active.mu.Unlock()
	s.active.synced = true
	if !s.active.owed {
		return
	}
	s.active.owed = false
	if _, err := s.threadsRT(ctx, "set-active", "threadId", s.active.id); err != nil {
		log.Printf("[threads-g23] activate: handing thread %s to Node: %v", s.active.id, err)
		return
	}
	log.Printf("[threads-g23] activate: thread %s handed to Node", s.active.id)
}
