//go:build !windows

package terminal

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G22: sessions opened while Node is idle broadcast from Go, reach Node's
// mirror through Resync, and close from Go only while Node never knew them.
func TestG22IdleSessions(t *testing.T) {
	nl := &nodeLog{}
	m := NewManager(nl.node)
	defer m.Shutdown()
	var idle atomic.Bool
	idle.Store(true)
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
	a, err := m.create(shSpec(t), "ws1", "th1", "a", false, true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.create(shSpec(t), "ws1", "th1", "b", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !got("terminal_created:"+a.id) || got("terminal_created:"+b.id) || nl.has("created:"+a.id) {
		t.Fatalf("idle create: sent %v, node %v", sent, nl.ops)
	}
	// Closed while idle: terminal_closed from Go, Node not asked.
	if ok, err := m.kill(b.id); !ok || err != nil {
		t.Fatal(ok, err)
	}
	waitFor(t, "b closed", 5*time.Second, func() bool { return got("terminal_closed:" + b.id) })
	if nl.has("ended:" + b.id) {
		t.Fatal("Node told of a session it never had")
	}
	idle.Store(false)
	m.Resync()
	if !nl.has("created:"+a.id) || nl.has("created:"+b.id) {
		t.Fatalf("resync: %v", nl.ops)
	}
	m.Resync() // once
	n := 0
	for _, op := range nl.ops {
		if op == "created:"+a.id {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("resync twice: %v", nl.ops)
	}
	if ok, err := m.kill(a.id); !ok || err != nil {
		t.Fatal(ok, err)
	}
	waitFor(t, "a ended", 5*time.Second, func() bool { return nl.has("ended:" + a.id) })
	if got("terminal_closed:" + a.id) {
		t.Fatal("Go broadcast a close Node owns")
	}
	// Node up: a new session is Node's, as before.
	c, err := m.create(shSpec(t), "ws1", "th1", "c", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !nl.has("created:"+c.id) || got("terminal_created:"+c.id) {
		t.Fatalf("up create: sent %v, node %v", sent, nl.ops)
	}
}
