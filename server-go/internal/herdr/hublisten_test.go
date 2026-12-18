package herdr

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestHubListenerHandle(t *testing.T) {
	now := 1_800_000_000_000.0
	use := &PaneUse{Now: func() float64 { return now }}
	gate := &PhoneAlertGate{}
	var changes []string
	var usedFirst []float64
	status := NewAgentStatus(AgentStatusOptions{
		Watched: func(string) bool { return false },
		FollowTask: func(c *jsonx.Object) {
			changes = append(changes, strVal(c, "pane_id")+":"+strVal(c, "to"))
			usedFirst = append(usedFirst, use.LastUsed(strVal(c, "pane_id")))
		},
		Muted: func(string, string) bool { return true },
		Now:   func() float64 { return now },
		After: func(float64, func()) {},
	})
	p := HubListenerParts{Use: use, Status: status, PhoneAlerts: gate, Now: func() float64 { return now }}

	// The panes of the first snapshot were there before; one after is new.
	p.Handle(obj("type", "snapshot", "snapshot", obj("panes", []any{obj("pane_id", "p1")})))
	p.Handle(obj("type", "snapshot", "snapshot", obj("panes", []any{obj("pane_id", "p1"), obj("pane_id", "p2")})))
	gate.mu.Lock()
	p1, p2, started := gate.born["p1"], gate.born["p2"], gate.started
	gate.mu.Unlock()
	if p1 != 0 || p2 != now || !started {
		t.Fatalf("the gate saw p1 born %v, p2 %v, started %v", p1, p2, started)
	}

	now += 1_000
	p.Handle(obj("type", "status", "change", obj("pane_id", "p1", "tab_id", "t", "workspace_id", "w", "agent", "claude", "title", "", "from", "working", "to", "done", "at", now)))
	if len(changes) != 1 || changes[0] != "p1:done" {
		t.Fatalf("statusChanged got %v", changes)
	}
	if usedFirst[0] != now {
		t.Fatalf("the pane was marked used at %v, before statusChanged: want %v", usedFirst[0], now)
	}
	// A message of another type, or a status without its change, is let be.
	p.Handle(obj("type", "herdr", "online", true))
	p.Handle(obj("type", "status"))
	if len(changes) != 1 {
		t.Fatalf("changes %v", changes)
	}
	// Every part nil: nothing to do, nothing breaks.
	HubListenerParts{}.Handle(obj("type", "snapshot", "snapshot", nil))
	HubListenerParts{}.Handle(obj("type", "status", "change", obj("pane_id", "p1")))
}

func TestHubListenerQueue(t *testing.T) {
	// The hub calls its listeners holding its lock; what they run takes
	// that lock again (currentSnapshot, redecorate) and must not deadlock.
	var hubMu sync.Mutex
	var got []string
	var gotMu sync.Mutex
	l := NewHubListener(func(m *jsonx.Object) {
		hubMu.Lock()
		hubMu.Unlock()
		n := strVal(m, "n")
		if n == "bad" {
			panic("a bad message")
		}
		gotMu.Lock()
		got = append(got, n)
		gotMu.Unlock()
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		hubMu.Lock()
		for _, n := range []string{"a", "b", "bad", "c"} {
			l.Listen(obj("n", n))
		}
		hubMu.Unlock()
		for _, n := range []string{"d", "e"} {
			l.Listen(obj("n", n))
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Listen blocked the hub")
	}
	l.Wait()
	gotMu.Lock()
	defer gotMu.Unlock()
	if strings.Join(got, "") != "abcde" {
		t.Fatalf("handled %v, want a b c d e in order", got)
	}
}

func TestHubListenerMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	i := strings.Index(src, "this.hub.join(message => {")
	if i < 0 {
		t.Fatal("index.ts no longer joins the hub")
	}
	j := strings.Index(src[i:], "this.hub.start();")
	if j < 0 {
		t.Fatal("the join block has no end")
	}
	block := src[i : i+j]
	// The calls in the order Handle makes them.
	order := []string{
		"if (message.type === 'herdr') this.onHerdrState(message.online === true);",
		"if (message.type === 'status') {",
		"this.used(message.change.pane_id);",
		"this.statusChanged(message.change);",
		"if (message.change.to === 'working') this.cancelScheduledResumeBecauseWorking(message.change.pane_id);",
		"if (message.type === 'snapshot') {",
		"this.announceMigrate();",
		"this.noteUse(message.snapshot);",
		"this.nameNewPanes(message.snapshot);",
		"this.phoneAlerts.seen(",
		"this.activity.update(message.snapshot);",
		"this.nameCodexSessions(message.snapshot);",
		"this.nameClaudeSessions(message.snapshot);",
		"this.namePiSessions(message.snapshot);",
		"void this.checkHeldPi(message.snapshot);",
		"this.agy.panes(",
	}
	at := 0
	for _, line := range order {
		k := strings.Index(block[at:], line)
		if k < 0 {
			t.Fatalf("the join block no longer has %q after what came before", line)
		}
		at += k + len(line)
	}
	if n := strings.Count(block, "this."); n != 16 {
		t.Fatalf("the join block makes %d calls on the service, 16 when Handle was ported: port what changed", n)
	}
}
