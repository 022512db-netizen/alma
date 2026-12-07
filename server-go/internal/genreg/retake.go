package genreg

import "log"

// Retake (G25) hands the thread's generation from the Go turn oldTurn to
// newTurn, the next attempt of the same generation: Node's executeWithRetry
// keeps one activeGenerations entry across its attempts, so a Node-less
// turn's retry keeps the entry (and its generation id) and only the turn id
// moves. A Node-less mark moves with it. false: the entry is not oldTurn's
// any more (stopped, superseded) — nothing changes.
func (r *Registry) Retake(threadID, oldTurn, newTurn string) bool {
	if threadID == "" || oldTurn == "" || newTurn == "" {
		return false
	}
	r.mu.Lock()
	e, held := r.m[threadID]
	ok := held && e.Owner == OwnerGo && e.TurnID == oldTurn
	if ok {
		wasLocal := r.local[threadID] == oldTurn
		r.setLocked(threadID, Entry{Owner: OwnerGo, TurnID: newTurn, Gid: e.Gid})
		if wasLocal {
			r.local[threadID] = newTurn
		}
		if r.retaken == nil {
			r.retaken = map[string]map[string]string{}
		}
		if r.retaken[threadID] == nil {
			r.retaken[threadID] = map[string]string{}
		}
		r.retaken[threadID][oldTurn] = newTurn
	}
	r.mu.Unlock()
	if ok {
		log.Printf("[genreg] thread %s: go turn %s retried as %s (generation %d)", threadID, oldTurn, newTurn, e.Gid)
		r.notify()
	}
	return ok
}

// currentLocked follows turnID through the thread's retakes to the attempt
// that holds the generation now (turnID itself when it was never retried).
func (r *Registry) currentLocked(threadID, turnID string) string {
	m := r.retaken[threadID]
	for i := 0; i <= len(m); i++ {
		next, ok := m[turnID]
		if !ok {
			break
		}
		turnID = next
	}
	return turnID
}
