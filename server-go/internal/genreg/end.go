package genreg

import "log"

// EndGoTurn (lifecycle endgame F3) deletes the entry of the Go turn turnID
// at its end, in Go, ahead of Node's delete: the thread is idle in Go's
// registry before its thread_generating:false goes out. Only the turn's own
// entry goes — a newer generation (another turn, a Node set) stays. The
// generation id is returned for Node's mirror, which deletes the same
// controller on Go's frame (its own delete frame then finds nothing here).
func (r *Registry) EndGoTurn(threadID, turnID string) (gid uint64, ok bool) {
	if threadID == "" || turnID == "" {
		return 0, false
	}
	r.mu.Lock()
	e, held := r.m[threadID]
	// A stop that named an attempt the retry shell has since retried
	// (retake.go) ends the attempt that holds the generation now.
	cur := r.currentLocked(threadID, turnID)
	ok = held && e.Owner == OwnerGo && e.TurnID == cur
	if ok {
		gid = e.Gid
		r.deleteLocked(threadID)
	}
	r.mu.Unlock()
	if ok {
		if cur != turnID {
			log.Printf("[genreg] thread %s: go turn %s (retried as %s) ended in Go (generation %d)", threadID, turnID, cur, gid)
			r.notify()
			return gid, ok
		}
		log.Printf("[genreg] thread %s: go turn %s ended in Go (generation %d)", threadID, turnID, gid)
		r.notify()
	}
	return gid, ok
}
