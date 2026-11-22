package threads

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/store"
)

func idleStopDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, is_generating INTEGER NOT NULL DEFAULT 0, updated_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO chat_threads VALUES ('th1', 1, 'old'), ('th2', 0, 'old')`); err != nil {
		t.Fatal(err)
	}
	return db
}

// holds sends Node's stop_hold frame and waits until Go applied it (a fence
// is answered after every frame Node sent before it).
func (h *ctlHarness) holds(t *testing.T, frame string) {
	t.Helper()
	if err := h.up.Write(t.Context(), websocket.MessageText, []byte(frame)); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Fence(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (h *ctlHarness) count(prefix string) int {
	n := 0
	for _, e := range h.log.snapshot() {
		if strings.HasPrefix(e, prefix) {
			n++
		}
	}
	return n
}

func (h *ctlHarness) waitCount(t *testing.T, prefix string, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for h.count(prefix) < n {
		if time.Now().After(deadline) {
			t.Fatalf("want %d %q in %v", n, prefix, h.log.snapshot())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestIdleStopServedInGo (G6a): with Node's holds known, a stop of a thread
// with no generation is the reset in Go — the write where is_generating is
// set, then the reset broadcast — and never reaches Node's handler. A held
// thread, a busy thread, unknown holds and the kill switch go to Node.
func TestIdleStopServedInGo(t *testing.T) {
	h := newCtlHarness(t)
	db := idleStopDB(t)
	h.svc.ctl.DB = func() *sql.DB { return db }

	// Holds not synced yet: Node serves it.
	h.write(t, `{"type":"stop_generation","data":{"threadId":"th1"}}`)
	h.waitCount(t, "node:message stop_generation", 1)

	h.holds(t, `{"type":"__alma_go","op":"stop_hold","action":"sync","ids":["held"]}`)
	h.write(t, `{"type":"stop_generation","data":{"threadId":"th1"}}`)
	h.waitCount(t, "node:broadcast thread_generating", 1)
	var gen int
	var at string
	if err := db.QueryRow(`SELECT is_generating, updated_at FROM chat_threads WHERE id = 'th1'`).Scan(&gen, &at); err != nil {
		t.Fatal(err)
	}
	if gen != 0 || at == "old" {
		t.Fatalf("th1 after the stop: is_generating %d, updated_at %q", gen, at)
	}
	// An idle thread: the broadcast, no write.
	h.write(t, `{"type":"stop_generation","data":{"threadId":"th2"}}`)
	h.waitCount(t, "node:broadcast thread_generating", 2)
	if err := db.QueryRow(`SELECT updated_at FROM chat_threads WHERE id = 'th2'`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	if at != "old" {
		t.Fatalf("th2's updated_at written: %q", at)
	}
	// The fence comes before the decision.
	evs := h.log.snapshot()
	if i, j := indexOf(evs, "node:fence"), indexOf(evs, "node:broadcast thread_generating"); i < 0 || i > j {
		t.Fatalf("no fence before the reset: %v", evs)
	}

	// Held (startup subagent resume, a finish tail): Node's.
	h.write(t, `{"type":"stop_generation","data":{"threadId":"held"}}`)
	h.waitCount(t, "node:message stop_generation", 2)
	h.holds(t, `{"type":"__alma_go","op":"stop_hold","threadId":"th3","held":true}`)
	h.write(t, `{"type":"stop_generation","data":{"threadId":"th3"}}`)
	h.waitCount(t, "node:message stop_generation", 3)
	h.holds(t, `{"type":"__alma_go","op":"stop_hold","threadId":"th3","held":false}`)
	h.write(t, `{"type":"stop_generation","data":{"threadId":"th3"}}`)
	h.waitCount(t, "node:broadcast thread_generating", 3)

	// A generation Node runs (or a claimed send): Node's.
	send(t, h.up, envelope{Type: "__alma_go", Op: "gen", Action: "set", ThreadID: "th4"})
	h.holds(t, `{"type":"__alma_go","op":"stop_hold","threadId":"x","held":false}`)
	h.write(t, `{"type":"stop_generation","data":{"threadId":"th4"}}`)
	h.waitCount(t, "node:message stop_generation", 4)

	// The kill switch.
	t.Setenv("ALMA_NODE_GEN_TURN_ENTRY", "1")
	h.write(t, `{"type":"stop_generation","data":{"threadId":"th2"}}`)
	h.waitCount(t, "node:message stop_generation", 5)
	if n := h.count("node:broadcast thread_generating"); n != 3 {
		t.Fatalf("%d reset broadcasts, want 3: %v", n, h.log.snapshot())
	}
	// The payload Node broadcasts, byte for byte as its own reset's.
	h.node.stMu.Lock()
	got := append([]string(nil), h.node.bcasts...)
	h.node.stMu.Unlock()
	want := []string{
		`{"type":"thread_generating","data":{"id":"th1","isGenerating":false,"reason":"reset"}}`,
		`{"type":"thread_generating","data":{"id":"th2","isGenerating":false,"reason":"reset"}}`,
		`{"type":"thread_generating","data":{"id":"th3","isGenerating":false,"reason":"reset"}}`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("broadcasts:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestStopHoldsForgottenWhenBridgeDown: a new bridge must sync Node's holds
// again before Go serves an idle stop.
func TestStopHoldsForgottenWhenBridgeDown(t *testing.T) {
	s := &Service{}
	s.onStopHold(envelope{Op: "stop_hold", Action: "sync", IDs: []string{"a"}})
	held := true
	s.onStopHold(envelope{Op: "stop_hold", ThreadID: "b", Held: &held})
	if !s.holdsKnown || !s.holds["a"] || !s.holds["b"] {
		t.Fatalf("holds %v known %v", s.holds, s.holdsKnown)
	}
	held = false
	s.onStopHold(envelope{Op: "stop_hold", ThreadID: "a", Held: &held})
	if s.holds["a"] {
		t.Fatal("a still held")
	}
	s.forgetStopHolds()
	if s.holdsKnown || len(s.holds) != 0 {
		t.Fatalf("after bridge down: holds %v known %v", s.holds, s.holdsKnown)
	}
}

// TestPluginGate (G6b): a claimed generate_response carries Go's plugin
// gate for its model; other frames, unclaimed sends and the kill switch
// carry none.
func TestPluginGate(t *testing.T) {
	var asked []string
	s := &Service{ctl: &Controls{PluginGate: func(_ context.Context, model string) bool {
		asked = append(asked, model)
		return strings.HasPrefix(model, "plugin:")
	}}}
	cl := claimRef{ID: "c1"}
	gate := func(msg string, cl claimRef) string {
		b := s.pluginGate([]byte(msg), cl)
		if b == nil {
			return "nil"
		}
		return map[bool]string{true: "true", false: "false"}[*b]
	}
	for _, c := range []struct{ msg, want string }{
		{`{"type":"generate_response","data":{"threadId":"t","model":"p1:m"}}`, "false"},
		{`{"type":"generate_response","data":{"threadId":"t","model":"plugin:x:m"}}`, "true"},
		{`{"type":"generate_response","data":{"threadId":"t"}}`, "nil"},
		{`{"type":"stop_generation","data":{"threadId":"t","model":"p1:m"}}`, "nil"},
	} {
		if got := gate(c.msg, cl); got != c.want {
			t.Errorf("%s: %s, want %s", c.msg, got, c.want)
		}
	}
	if got := gate(`{"type":"generate_response","data":{"threadId":"t","model":"p1:m"}}`, claimRef{}); got != "nil" {
		t.Errorf("unclaimed send: %s", got)
	}
	t.Setenv("ALMA_NODE_GEN_TURN_ENTRY", "1")
	if got := gate(`{"type":"generate_response","data":{"threadId":"t","model":"p1:m"}}`, cl); got != "nil" {
		t.Errorf("kill switch: %s", got)
	}
	if strings.Join(asked, ",") != "p1:m,plugin:x:m" {
		t.Errorf("asked %v", asked)
	}
}
