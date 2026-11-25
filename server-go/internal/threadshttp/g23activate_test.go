package threadshttp

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG23ActivateIdle: while Node is idle with no plugin, an activation is
// answered here and Node is not asked; the next healthy child is handed
// the last thread (set-active), once; after that, and with the kill switch
// or a plugin on, Node activates. An unknown thread is still a 404.
func TestG23ActivateIdle(t *testing.T) {
	db, reg, svc := setupB26(t)
	t.Setenv("ALMA_NODE_GEN_LAZY_ACTIVATE", "")
	node := &b29Node{resp: func(*jsonx.Object) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("found", true)
		return o
	}}
	svc.Node = node.call
	idle := true
	svc.ActivateIdle = func(context.Context) bool { return idle }
	thread(t, db, "ta", "A", `{}`)
	thread(t, db, "tb", "B", `{}`)
	activate := func(id string, want int) {
		t.Helper()
		rec, err := routetest.Do(t, reg, "POST", "/api/threads/"+id+"/activate", "")
		if err != nil || rec.Code != want {
			t.Fatalf("activate %s: %v %d %s", id, err, rec.Code, rec.Body.String())
		}
		if want == 200 && rec.Body.String() != `{"success":true}` {
			t.Fatalf("activate %s: %s", id, rec.Body.String())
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
	activate("ta", 200)
	activate("tb", 200)
	activate("nope", 404)
	if got := ops(); len(got) != 0 {
		t.Fatalf("idle: Node asked %v", got)
	}

	// The kill switch: Node's, and what Go kept is no longer owed.
	t.Setenv("ALMA_NODE_GEN_LAZY_ACTIVATE", "1")
	activate("ta", 200)
	t.Setenv("ALMA_NODE_GEN_LAZY_ACTIVATE", "")
	svc.ResyncActive(context.Background())
	if got := ops(); len(got) != 1 || got[0] != `"activate" "ta"` {
		t.Fatalf("kill switch: %v", got)
	}

	// A fresh service: idle activations, then the child comes up.
	svc.active = activeState{}
	node.ops = nil
	activate("ta", 200)
	activate("tb", 200)
	svc.ResyncActive(context.Background())
	svc.ResyncActive(context.Background()) // a restart: nothing owed
	if got := ops(); len(got) != 1 || got[0] != `"set-active" "tb"` {
		t.Fatalf("hand-over: %v", got)
	}
	// Synced: Node's from now on, even if the idle check still says idle.
	activate("ta", 200)
	if got := ops(); len(got) != 2 || got[1] != `"activate" "ta"` {
		t.Fatalf("after hand-over: %v", got)
	}

	// A plugin on (or Node up): Node's.
	svc.active = activeState{}
	node.ops = nil
	idle = false
	activate("tb", 200)
	svc.ResyncActive(context.Background())
	if got := ops(); len(got) != 1 || got[0] != `"activate" "tb"` {
		t.Fatalf("not idle: %v", got)
	}
}
