//go:build !windows

package terminal

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG238Parked: a session Node mirrored is Go's again after a park: its
// end broadcasts terminal_closed from Go (Node not asked), and a session
// still open reaches the next Node's mirror through Resync. The kill switch
// keeps them Node's.
func TestG238Parked(t *testing.T) {
	for _, kill := range []bool{false, true} {
		nl := &nodeLog{}
		m := NewManager(nl.node)
		var idle atomic.Bool
		var mu sync.Mutex
		var sent []string
		m.Idle = idle.Load
		m.Broadcast = func(typ string, data any) {
			o, _ := jsonx.AsObject(data)
			mu.Lock()
			sent = append(sent, typ+":"+jsonx.ToString(o.Val("sessionId")))
			mu.Unlock()
		}
		got := func(x string) bool {
			mu.Lock()
			defer mu.Unlock()
			for _, s := range sent {
				if s == x {
					return true
				}
			}
			return false
		}
		if kill {
			t.Setenv("ALMA_NODE_PARK_REARM", "1")
		}
		// Node up: both sessions are mirrored by Node.
		a, err := m.create(shSpec(t), "ws1", "th1", "a", false, true)
		if err != nil {
			t.Fatal(err)
		}
		b, err := m.create(shSpec(t), "ws1", "th1", "b", false, true)
		if err != nil {
			t.Fatal(err)
		}
		if !nl.has("created:"+a.id) || !nl.has("created:"+b.id) {
			t.Fatalf("up create: %v", nl.ops)
		}
		// The park.
		idle.Store(true)
		m.Parked()
		if ok, err := m.kill(b.id); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if kill {
			waitFor(t, "b ended to Node", 5*time.Second, func() bool { return nl.has("ended:" + b.id) })
			m.Shutdown()
			continue
		}
		waitFor(t, "b closed from Go", 5*time.Second, func() bool { return got("terminal_closed:" + b.id) })
		if nl.has("ended:" + b.id) {
			t.Fatal("a parked Node was asked")
		}
		// The next wake: Node's new mirror gets a.
		idle.Store(false)
		m.Resync()
		n := 0
		nl.mu.Lock()
		for _, op := range nl.ops {
			if op == "created:"+a.id {
				n++
			}
		}
		nl.mu.Unlock()
		if n != 2 {
			t.Fatalf("a mirrored %d times, want 2 (before and after the park): %v", n, nl.ops)
		}
		m.Shutdown()
	}
}
