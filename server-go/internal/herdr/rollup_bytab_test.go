package herdr

import (
	"math"
	"math/rand"
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// agentStatusesByTab gives, for every tab id, what the walk over every
// pane RollUp did before gives.
func TestAgentStatusesByTabMatchesWalk(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	shared := jsonx.NewObject()
	ids := []any{"t1", "t2", "t3", 1.0, 2.0, true, math.NaN(), shared, nil, ""}
	statuses := []any{"working", "idle", "blocked", nil, 3.0}
	agents := []any{"claude", "pi", nil, "", false}
	for round := 0; round < 200; round++ {
		var panes []any
		for i := 0; i < rng.Intn(40); i++ {
			if rng.Intn(15) == 0 {
				panes = append(panes, "not a pane")
				continue
			}
			p := jsonx.NewObject()
			if rng.Intn(10) > 0 {
				p.Set("tab_id", ids[rng.Intn(len(ids))])
			}
			if a := agents[rng.Intn(len(agents))]; a != nil {
				p.Set("agent", a)
			}
			if s := statuses[rng.Intn(len(statuses))]; s != nil {
				p.Set("agent_status", s)
			}
			panes = append(panes, p)
		}
		byTab := agentStatusesByTab(panes)
		for _, tid := range ids {
			if !jsonx.Truthy(tid) || !scalarJS(tid) {
				continue
			}
			var want []any
			for _, pv := range panes {
				if p := objOf(pv); p != nil && sameJS(p.Val("tab_id"), tid) && jsonx.Truthy(p.Val("agent")) {
					want = append(want, orEmpty(p.Val("agent_status")))
				}
			}
			if got := byTab[tid]; !reflect.DeepEqual(got, want) {
				t.Fatalf("round %d tab %v: got %v want %v", round, tid, got, want)
			}
		}
	}
}
