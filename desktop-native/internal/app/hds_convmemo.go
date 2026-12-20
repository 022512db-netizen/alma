package app

import (
	"slices"
	"unsafe"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdsConvMemo keeps herdr.Conversations for the snapshots and activity it
// was read from. The agents list reads it every build, and while an agent
// works the window builds up to 30 times a second (its shimmer and clock)
// with the snapshot unchanged: titles, leads and the workspace order were
// worked out again for every tab each time. A snapshot is the store's at a
// Seq, and an activity's maps are replaced, never written, when it changes
// (herdr/activity.go), so the same store, Seq and maps are the same list.
type hdsConvMemo struct {
	ent  [4]hdsConvEnt
	next int
}

type hdsConvEnt struct {
	store       *herdr.Store
	seq         uint64
	times, seen map[string]int64
	base        int64
	pid         string
	list        []herdr.Conversation
}

// sameMap reports whether a and b are the same map, not equal ones.
func sameMap(a, b map[string]int64) bool {
	return *(*unsafe.Pointer)(unsafe.Pointer(&a)) == *(*unsafe.Pointer)(unsafe.Pointer(&b))
}

// get is herdr.Conversations(sel.State.Snapshot, act, pid), a copy the
// caller may change.
func (m *hdsConvMemo) get(sel hdsSel, act *herdr.ActivityState, pid string) []herdr.Conversation {
	if sel.Store == nil || act == nil {
		return herdr.Conversations(sel.State.Snapshot, act, pid)
	}
	return slices.Clone(m.view(sel, act, pid))
}

// view is get's list itself, to read and never change.
func (m *hdsConvMemo) view(sel hdsSel, act *herdr.ActivityState, pid string) []herdr.Conversation {
	if sel.Store == nil || act == nil {
		return herdr.Conversations(sel.State.Snapshot, act, pid)
	}
	for i := range m.ent {
		e := &m.ent[i]
		if e.store == sel.Store && e.seq == sel.State.Seq && e.pid == pid && e.base == act.Baseline &&
			sameMap(e.times, act.Times) && sameMap(e.seen, act.Seen) {
			return e.list
		}
	}
	list := herdr.Conversations(sel.State.Snapshot, act, pid)
	m.ent[m.next] = hdsConvEnt{sel.Store, sel.State.Seq, act.Times, act.Seen, act.Baseline, pid, list}
	m.next = (m.next + 1) % len(m.ent)
	return list
}
