package threadshttp

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG238bActivateParked: after a park, activations are Go's again while
// the child is idle, and the next healthy child is handed the last thread
// activated, Node's activation included; the kill switch keeps them Node's.
func TestG238bActivateParked(t *testing.T) {
	for _, kill := range []bool{false, true} {
		db, reg, svc := setupB26(t)
		t.Setenv("ALMA_NODE_GEN_LAZY_ACTIVATE", "")
		node := &b29Node{resp: func(*jsonx.Object) *jsonx.Object {
			o := jsonx.NewObject()
			o.Set("found", true)
			return o
		}}
		svc.Node = node.call
		idle := false
		svc.ActivateIdle = func(context.Context) bool { return idle }
		thread(t, db, "ta", "A", `{}`)
		activate := func(id string) {
			t.Helper()
			rec, err := routetest.Do(t, reg, "POST", "/api/threads/"+id+"/activate", "")
			if err != nil || rec.Code != 200 {
				t.Fatalf("activate %s: %v %d %s", id, err, rec.Code, rec.Body.String())
			}
		}
		ops := func() []string {
			node.mu.Lock()
			defer node.mu.Unlock()
			var out []string
			for _, o := range node.ops {
				out = append(out, jsonx.MarshalString(o.Val("op"))+" "+jsonx.MarshalString(o.Val("threadId")))
			}
			return out
		}
		svc.ResyncActive(context.Background()) // Node up
		activate("ta")                         // Node's
		if kill {
			t.Setenv("ALMA_NODE_PARK_REARM", "1")
		}
		svc.Parked()
		idle = true
		activate("ta")
		got := ops()
		if kill {
			if len(got) != 2 || got[1] != `"activate" "ta"` {
				t.Fatalf("kill switch: %v", got)
			}
			continue
		}
		if len(got) != 1 {
			t.Fatalf("parked: Node asked %v", got)
		}
		svc.ResyncActive(context.Background()) // the next wake
		if got := ops(); len(got) != 2 || got[1] != `"set-active" "ta"` {
			t.Fatalf("next wake: %v", got)
		}
	}
}
