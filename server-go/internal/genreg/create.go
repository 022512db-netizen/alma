package genreg

// Lifecycle endgame F1: Go mints a Go turn's generation.
//
// Before F1 every generation id was Node's (generationId, one per
// AbortController object) and Go's registry learned it from Node's gen set.
// Now, for a turn Go decides to start — a send it claimed (decision turn or
// supersede), a Go-started turn (StartTurn, the settle follow-up), a Go
// retry's reset — Go reserves the id first and hands it to Node with the
// send (or the reset). Node makes the controller for that id and sends
// {op:"gen", action:"create", gid}; Create applies Go's reservation. Node's
// activeGenerations then holds a generation Go named, so a later slice can
// end or abort it from Go's frames.

import "log"

// GoGidBase is where the ids Go mints start: far above Node's own counter
// (1, 2, … per controller object), so the two never meet. Below 2^53, so a
// JS number holds every one exactly.
const GoGidBase uint64 = 1 << 40

// IsGoGid reports whether gid is one Go minted.
func IsGoGid(gid uint64) bool { return gid > GoGidBase }

type reservation struct {
	threadID string
	claimID  string // "" for a retry's reset
}

// maxReservations bounds the reservations nothing consumed (a send Node
// folded or kept, a reset after which the turn stopped). A reservation
// outlives its claim — a turn Node queued may make its controller after
// claim_end — so the bound, not the claim, drops it: past twice the bound,
// all but the newest maxReservations go. A create for a dropped one is
// still applied (and warned).
const maxReservations = 4096

// Reserve mints a generation id for a turn Go is about to hand Node on the
// thread (claimID = the send's claim; "" for a retry's reset).
func (r *Registry) Reserve(threadID, claimID string) uint64 {
	if threadID == "" {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.minted++
	gid := GoGidBase + r.minted
	if r.reserved == nil {
		r.reserved = map[uint64]reservation{}
	}
	r.reserved[gid] = reservation{threadID: threadID, claimID: claimID}
	if len(r.reserved) > 2*maxReservations {
		for old := range r.reserved {
			if old+uint64(maxReservations) <= gid {
				delete(r.reserved, old)
			}
		}
	}
	return gid
}

// Reserved reports whether gid is reserved and not yet created (tests).
func (r *Registry) Reserved(gid uint64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.reserved[gid]
	return ok
}

// Create applies Node's gen create: the controller of a generation Go
// reserved exists now. The entry is recorded as a set is (owner node until
// turn_run). ok = the id was Go's reservation for this thread; a create Go
// did not reserve is applied all the same — Node's map holds it — and
// warned.
func (r *Registry) Create(threadID string, gid uint64) bool {
	if threadID == "" || gid == 0 {
		return false
	}
	r.mu.Lock()
	res, reserved := r.reserved[gid]
	delete(r.reserved, gid)
	prev, had := r.m[threadID]
	r.setLocked(threadID, Entry{Owner: OwnerNode, Gid: gid})
	r.mu.Unlock()
	ok := reserved && res.threadID == threadID
	if ok {
		log.Printf("[genreg] thread %s: generation %d created from Go's reservation", threadID, gid)
	} else {
		log.Printf("[genreg] WARN thread %s: generation %d created without Go's reservation (reserved for %q)", threadID, gid, res.threadID)
	}
	if had && prev.Owner == OwnerGo {
		log.Printf("[genreg] thread %s: go turn %s superseded (owner node)", threadID, prev.TurnID)
	}
	return ok
}
