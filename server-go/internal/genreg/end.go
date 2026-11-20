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
	ok = held && e.Owner == OwnerGo && e.TurnID == turnID
	if ok {
		gid = e.Gid
		r.deleteLocked(threadID)
	}
	r.mu.Unlock()
	if ok {
		log.Printf("[genreg] thread %s: go turn %s ended in Go (generation %d)", threadID, turnID, gid)
		r.notify()
	}
	return gid, ok
}
