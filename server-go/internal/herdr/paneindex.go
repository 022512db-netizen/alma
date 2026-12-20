package herdr

import (
	"sync/atomic"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// paneIndex finds a pane of a snapshot by its id without walking the
// list: the hub asks for each pane's session several times on every read
// (health, transcript, sleep sweep), and a walk of ~500 panes each time
// was a scan of the whole snapshot per pane. The index is made once per
// snapshot (per panes list) and read by any number of goroutines.
type paneIndex struct {
	last atomic.Pointer[paneIndexed]
}

type paneIndexed struct {
	panes []any // the list indexed, told apart by its backing array
	byID  map[string]*jsonx.Object
}

// find is the first pane in snapshot's panes whose pane_id is paneID, as
// the walk over asAnyList(snapshot.panes) with jsSame gives; nil for none.
func (x *paneIndex) find(snapshot any, paneID string) *jsonx.Object {
	panes := asAnyList(ccGet(snapshot, "panes"))
	if len(panes) == 0 {
		return nil
	}
	ix := x.last.Load()
	if ix == nil || !sameList(ix.panes, panes) {
		ix = &paneIndexed{panes: panes, byID: make(map[string]*jsonx.Object, len(panes))}
		for _, v := range panes {
			p := objOf(v)
			if p == nil {
				continue
			}
			id, ok := p.Val("pane_id").(string)
			if !ok {
				continue
			}
			if _, dup := ix.byID[id]; !dup {
				ix.byID[id] = p
			}
		}
		x.last.Store(ix)
	}
	p := ix.byID[paneID]
	if p == nil {
		return nil
	}
	// A pane changed in place since the index was made: walk, as before.
	if id, _ := p.Val("pane_id").(string); id != paneID {
		for _, v := range panes {
			if q := objOf(v); q != nil && jsSame(q.Val("pane_id"), paneID) {
				return q
			}
		}
		return nil
	}
	return p
}

// sameList is whether a and b are the same backing list (not just equal).
func sameList(a, b []any) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}
