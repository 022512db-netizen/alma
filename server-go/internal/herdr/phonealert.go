package herdr

// Which herdr status changes reach the phone as a push
// (phone-alert-gate.ts PhoneAlertGate).

import (
	"sync"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const (
	// PhoneAlertStartupMS: a pane this young is still starting its agent,
	// and what it flips through is no turn of the user's.
	PhoneAlertStartupMS = 20_000
	// PhoneAlertBlockedAfterWorkMS: a blocked pane that last worked longer
	// ago than this was redrawn, not stopped on a question.
	PhoneAlertBlockedAfterWorkMS = 120_000
	// PhoneAlertDoneCooldownMS: a second Finished from the same pane this
	// soon is the same turn settling.
	PhoneAlertDoneCooldownMS = 60_000
)

// PhoneAlertGate keeps a pane opened from being pushed before anyone asked
// it anything, an idle pane from being pushed Needs your input, and one turn
// from finishing twice. It takes every change, working included, so it
// knows when each pane last worked.
type PhoneAlertGate struct {
	mu       sync.Mutex
	born     map[string]float64
	worked   map[string]float64
	finished map[string]float64
	started  bool
}

func (g *PhoneAlertGate) init() {
	if g.born == nil {
		g.born, g.worked, g.finished = map[string]float64{}, map[string]float64{}, map[string]float64{}
	}
}

func (g *PhoneAlertGate) birth(id string, now float64) {
	if _, ok := g.born[id]; !ok {
		if g.started {
			g.born[id] = now
		} else {
			g.born[id] = 0
		}
	}
}

// Seen is seen: the panes of a snapshot; a pane new since the first one
// was just opened.
func (g *PhoneAlertGate) Seen(paneIDs []string, now float64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.init()
	live := map[string]bool{}
	for _, id := range paneIDs {
		live[id] = true
	}
	for _, id := range paneIDs {
		g.birth(id, now)
	}
	for _, m := range []map[string]float64{g.born, g.worked, g.finished} {
		for id := range m {
			if !live[id] {
				delete(m, id)
			}
		}
	}
	g.started = true
}

// SeenSnapshot is the hub listener's seen call: the snapshot's pane ids.
func (g *PhoneAlertGate) SeenSnapshot(snapshot any, now float64) {
	ids := []string{}
	for _, p := range asAnyList(ccGet(snapshot, "panes")) {
		ids = append(ids, jsonx.ToString(ccGet(p, "pane_id")))
	}
	g.Seen(ids, now)
}

// Allow is allow: whether a status change goes to the phone.
func (g *PhoneAlertGate) Allow(change *jsonx.Object, now float64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.init()
	id := jsonx.ToString(change.Val("pane_id"))
	g.birth(id, now)
	to, from := change.Val("to"), change.Val("from")
	if to == "working" {
		g.worked[id] = now
		return false
	}
	if to != "blocked" && !(to == "done" && from == "working") {
		return false
	}
	if now-g.born[id] < PhoneAlertStartupMS {
		return false
	}
	if to == "blocked" {
		worked, ok := g.worked[id]
		return from == "working" || (ok && now-worked <= PhoneAlertBlockedAfterWorkMS)
	}
	if last, ok := g.finished[id]; ok && now-last < PhoneAlertDoneCooldownMS {
		return false
	}
	g.finished[id] = now
	return true
}
