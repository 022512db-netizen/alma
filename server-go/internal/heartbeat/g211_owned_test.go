package heartbeat

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// g211Node is a fake Node bridge recording its ops; adopt answers adoptErr.
type g211Node struct {
	mu       sync.Mutex
	ops      []string
	adoptErr string
}

func (n *g211Node) call(_ context.Context, body any) (any, error) {
	op, _ := body.(*jsonx.Object).Val("op").(string)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ops = append(n.ops, op)
	o := jsonx.NewObject()
	switch op {
	case "status":
		o.Set("lastHeartbeat", 1.0)
	case "adopt":
		if n.adoptErr != "" {
			o.Set("error", n.adoptErr)
		}
	}
	return o, nil
}

func (n *g211Node) list() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return strings.Join(n.ops, ",")
}

// A held heartbeat ticks in Go with Node up; one Go cannot run is handed
// to Node, which then holds it.
func TestG211OwnedTick(t *testing.T) {
	base := `{"general":{"defaultWorkspaceId":"ws1"},"heartbeat":{"threadId":"hb"}}`
	rig := func(t *testing.T) (*g36Env, *g211Node, *bool) {
		e := newG36(t, base, g36Now)
		e.thread(t, "hb", "ws1", "")
		e.file(t, "HEARTBEAT.md", "- ping\n")
		n := &g211Node{}
		owned := true
		e.s.Node = n.call
		e.s.Owned = func() bool { return owned }
		e.s.Release = func() bool {
			was := owned
			owned = false
			return was
		}
		t.Cleanup(e.s.Stop)
		return e, n, &owned
	}

	e, n, owned := rig(t)
	e.s.tick()
	if len(e.frames) != 1 || n.list() != "" || !*owned || e.s.Started() {
		t.Fatalf("Go tick: %v %q %v %v", e.frames, n.list(), *owned, e.s.Started())
	}

	// A tick Go cannot run: Node adopts it and gets the tick.
	e, n, owned = rig(t)
	e.s.config.Set("timezone", "Mars/Base")
	e.s.tick()
	if len(e.frames) != 0 || n.list() != "adopt,status,tick,status" || *owned || !e.s.Started() {
		t.Fatalf("adopted: %v %q %v %v", e.frames, n.list(), *owned, e.s.Started())
	}
	if e.s.waking {
		t.Fatal("still waking")
	}

	// Node refuses: still Go's, the tick is dropped.
	e, n, owned = rig(t)
	n.adoptErr = "no"
	e.s.config.Set("timezone", "Mars/Base")
	e.s.tick()
	if n.list() != "adopt" || !*owned || e.s.Started() || e.s.waking {
		t.Fatalf("refused: %q %v %v", n.list(), *owned, e.s.Started())
	}

	// Not held: G22's woken tick, as before.
	e, n, _ = rig(t)
	e.s.Owned = nil
	e.s.config.Set("timezone", "Mars/Base")
	e.s.mu.Lock()
	e.s.started = true // Node's service started
	e.s.mu.Unlock()
	e.s.tick()
	if n.list() != "tick" {
		t.Fatalf("not held: %q", n.list())
	}
}

// A held heartbeat's routes answer in Go with Node up; a PUT restarts Go's
// timer without Node's configure.
func TestG211OwnedRoutes(t *testing.T) {
	s, fs, nl := newService(t, `{"heartbeat":{"intervalMinutes":45}}`)
	s.Owned = func() bool { return true }

	cfg := parse(t, call(t, s.getConfig, "GET", ""))
	if cfg.Val("intervalMinutes") != 45.0 || cfg.Val("enabled") != false {
		t.Fatalf("config: %s", jsonx.Marshal(cfg))
	}
	st := parse(t, call(t, s.status, "GET", ""))
	if st.Val("running") != true || st.Val("lastHeartbeat") != nil {
		t.Fatalf("status: %s", jsonx.Marshal(st))
	}
	out := parse(t, call(t, s.putConfig, "PUT", `{"enabled":true,"intervalMinutes":50}`))
	if out.Val("intervalMinutes") != 50.0 || out.Val("enabled") != true {
		t.Fatalf("put: %s", jsonx.Marshal(out))
	}
	hb, _ := jsonx.AsObject(fs.st.Val("heartbeat"))
	if hb == nil || hb.Val("intervalMinutes") != 50.0 || hb.Val("activeHoursStart") != 8.0 {
		t.Fatalf("saved: %s", jsonx.Marshal(fs.st))
	}
	s.mu.Lock()
	timer, started := s.stopT != nil, s.started
	s.mu.Unlock()
	if !timer || started || len(nl.ops) != 0 {
		t.Fatalf("timer %v started %v ops %v", timer, started, nl.ops)
	}
}
