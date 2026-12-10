package threadshttp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G208: with Node up, a loop write reaches Go's timer while Go holds the
// loops; a write Go gives to Node is told to it.
func TestG208LoopsOwned(t *testing.T) {
	db := routetest.DB(t, schema)
	node := &fakeNode{}
	var sent, timer, deferred []string
	svc := &Service{DB: func() *sql.DB { return db }, Node: node.call, ThreadSync: func(_ context.Context, typ string, data any) error {
		sent = append(sent, typ+" "+string(jsonx.Marshal(data)))
		return nil
	}}
	svc.NodeIdle = func() bool { return false }
	owned, inGo := true, true
	svc.LoopsOwned = func() bool { return owned }
	svc.IdleLoopWritten = func(id string, active, written bool) bool {
		timer = append(timer, fmt.Sprint(id, active, written))
		return inGo
	}
	svc.LoopDeferred = func(id string) { deferred = append(deferred, id) }
	reg := router.New("")
	Register(reg, svc)
	thread(t, db, "t", "T", `{}`)

	routetest.Obj(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"5m check"}`, 200)
	routetest.Obj(t, reg, "DELETE", "/api/threads/t/loop", "", 200)
	if len(node.ops) != 0 || strings.Join(timer, "|") != "ttrue true|tfalse true" || len(sent) != 2 ||
		!strings.HasPrefix(sent[0], `loop_updated {"threadId":"t","loop":{"prompt":"check"`) || !strings.Contains(sent[1], `"stoppedReason":"stopped by user"`) {
		t.Fatalf("owned: node %v timer %v sent %v", node.ops, timer, sent)
	}
	if len(deferred) != 0 {
		t.Fatalf("deferred: %v", deferred)
	}

	ctx := context.Background()
	sent = nil
	inGo = false // Go's timer gone: Node's
	if svc.loopWrittenIdle(ctx, "t", nil, false, false) || len(sent) != 0 {
		t.Fatal("answered in Go without Go's timer")
	}
	owned, inGo = false, true // not Go's, Node up: Node's
	if svc.loopWrittenIdle(ctx, "t", nil, false, false) {
		t.Fatal("answered in Go with Node up")
	}

	owned = true
	if _, err := routetest.Do(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"x","model":42}`); !errors.Is(err, httpx.ErrDefer) ||
		strings.Join(deferred, ",") != "t" {
		t.Fatalf("deferred write: %v %v", err, deferred)
	}
	routetest.Obj(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":" "}`, 400)
	if len(deferred) != 1 {
		t.Fatalf("a 400 was told: %v", deferred)
	}
}
