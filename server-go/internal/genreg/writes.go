package genreg

// B30: a write Go makes on an idle thread's path (the notice row) and the
// sends that must not overtake it.
//
// BeginWrite decides "idle" and opens the write in one step under the
// registry lock, the same lock a send's Claim takes on the client's read
// goroutine. So either the claim came first (the thread is Busy: no write)
// or the write did, and that send's forward waits (WaitWrites) until the
// write — the row, the path and Node's broadcast — has ended. Node then
// handles the send on a path that already ends with the row.

import (
	"log"
	"sync"
	"time"
)

type writeGate struct {
	n    int
	done chan struct{}
}

// BeginWrite opens a Go write on the thread unless it is Busy (a generation
// running, either owner, or a claimed send). end closes it (idempotent).
func (r *Registry) BeginWrite(threadID string) (end func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, running := r.m[threadID]; running || len(r.claims[threadID]) > 0 {
		return nil, false
	}
	if r.writes == nil {
		r.writes = map[string]*writeGate{}
	}
	g := r.writes[threadID]
	if g == nil {
		g = &writeGate{done: make(chan struct{})}
		r.writes[threadID] = g
	}
	g.n++
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			g.n--
			if g.n == 0 {
				close(g.done)
				if r.writes[threadID] == g {
					delete(r.writes, threadID)
				}
			}
		})
	}, true
}

// Writing reports whether a Go write is open on the thread.
func (r *Registry) Writing(threadID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.writes[threadID] != nil
}

// WaitWrites waits, at most timeout, until no Go write is open on the
// thread. It returns how long it waited and whether the writes ended.
func (r *Registry) WaitWrites(threadID string, timeout time.Duration) (time.Duration, bool) {
	start := time.Now()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		r.mu.Lock()
		g := r.writes[threadID]
		r.mu.Unlock()
		if g == nil {
			return time.Since(start), true
		}
		select {
		case <-g.done:
		case <-deadline.C:
			log.Printf("[genreg] WARN thread %s: a Go write still open after %v — the send goes on", threadID, timeout)
			return time.Since(start), false
		}
	}
}
