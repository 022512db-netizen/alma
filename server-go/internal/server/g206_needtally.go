package server

// G206: what a running Node is still used for. G19 logs the reason Node
// woke ("[GoLazy] wake <reason>") and nothing after: once the child is up,
// every later need (a route Go hands back, a bridge call, a WebSocket frame)
// went to it unseen, so a user's log could not show what keeps Node in use
// after launch. Each distinct later reason is now logged once per run,
// "[GoLazy] Node also needed: <reason>" (paths with ids folded as the
// proxy trace folds them), up to needTallyMax reasons; after that the need
// path is as cheap as before. Bridge calls that only refresh Node's caches
// (which an idle Node skips) show up too: they name their nodebridge
// function. Kill switch ALMA_GO_NEED_TALLY=0.

import (
	"log"
	"os"
	"sync"
)

const needTallyMax = 64

// needTally is the set of reasons logged so far.
type needTally struct {
	mu   sync.Mutex
	seen map[string]bool
	full bool
}

func needTallyOn() bool { return os.Getenv("ALMA_GO_NEED_TALLY") != "0" }

// open reports whether a new reason would still be logged.
func (t *needTally) open() bool {
	if !needTallyOn() {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.full
}

// note records reason and reports whether it is new (and so logged).
func (t *needTally) note(reason string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.full || t.seen[reason] {
		return false
	}
	if t.seen == nil {
		t.seen = map[string]bool{}
	}
	t.seen[reason] = true
	if len(t.seen) >= needTallyMax {
		t.full = true
	}
	return true
}

// tallyNeed logs a need of a Node that is already asked for, once per
// reason.
func (s *Server) tallyNeed(reason string) {
	if needTallyOn() && s.needs.note(reason) {
		log.Printf("[GoLazy] Node also needed: %s", reason)
	}
}
