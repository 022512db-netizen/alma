package threads

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/genreg"
)

// waitState waits for a state frame after the first n that satisfies ok.
func (h *ctlHarness) waitState(t *testing.T, what string, ok func(genregFrame) bool) genregFrame {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.node.stMu.Lock()
		for _, f := range h.node.states {
			if ok(f) {
				h.node.stMu.Unlock()
				return f
			}
		}
		h.node.stMu.Unlock()
		if time.Now().After(deadline) {
			last, n := h.node.lastState()
			t.Fatalf("no state frame with %s (%d frames, last %+v)", what, n, last)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestMirrorFramesAck: each numbered Node frame is acked in a state frame
// that already holds its change; the frames' vers increase.
func TestMirrorFramesAck(t *testing.T) {
	h := newCtlHarness(t)
	send(t, h.up, envelope{Type: "__alma_go", Op: "gen", Action: "set", ThreadID: "th1", Gid: 5, Seq: 1})
	send(t, h.up, envelope{Type: "__alma_go", Op: "turn_run", Seq: 2, Turn: json.RawMessage(`{"turnId":"u1","threadId":"th1"}`)})
	send(t, h.up, envelope{Type: "__alma_go", Op: "steer", Action: "set", ThreadID: "th1", IDs: []string{"s1", "s2"}, Seq: 3})
	f := h.waitState(t, "ack 3", func(f genregFrame) bool { return f.Ack == 3 })
	want := map[string]genreg.ThreadState{"th1": {Running: true, Owner: genreg.OwnerGo, TurnID: "u1", Gid: 5, Steers: []string{"s1", "s2"}}}
	if !reflect.DeepEqual(f.Threads, want) {
		t.Fatalf("state at ack 3: %+v", f.Threads)
	}
	h.waitState(t, "ack 1 without the owner", func(f genregFrame) bool {
		return f.Ack == 1 && f.Threads["th1"].Owner == genreg.OwnerNode && f.Threads["th1"].Gid == 5
	})
	send(t, h.up, envelope{Type: "__alma_go", Op: "steer", Action: "delete", ThreadID: "th1", Seq: 4})
	send(t, h.up, envelope{Type: "__alma_go", Op: "gen", Action: "delete", ThreadID: "th1", Seq: 5})
	h.waitState(t, "ack 5, empty", func(f genregFrame) bool { return f.Ack == 5 && len(f.Threads) == 0 })
	h.node.stMu.Lock()
	defer h.node.stMu.Unlock()
	for i := 1; i < len(h.node.states); i++ {
		if h.node.states[i].Ver <= h.node.states[i-1].Ver || h.node.states[i].Ack < h.node.states[i-1].Ack {
			t.Fatalf("frame %d out of order: %+v after %+v", i, h.node.states[i], h.node.states[i-1])
		}
	}
	// An unnumbered frame (TURNS off on Node's side) is not acked.
	if h.gen.State().Ack != 5 {
		t.Fatalf("ack %d", h.gen.State().Ack)
	}
}

// TestMirrorClaimBeforeSend: a claim's state frame reaches Node before the
// send it covers, and claim_end's ack carries the release.
func TestMirrorClaimBeforeSend(t *testing.T) {
	h := newCtlHarness(t)
	h.write(t, `{"type":"generate_response","data":{"threadId":"th2","userMessage":{"id":"m1"}}}`)
	env := h.nextMessage(t)
	if env.ClaimID == "" {
		t.Fatal("the send was not claimed")
	}
	// The claim's frame was written before the forward on the same socket,
	// and the fake Node reads in order: it is recorded already.
	h.node.stMu.Lock()
	claimed := false
	for _, f := range h.node.states {
		claimed = claimed || f.Threads["th2"].Claims == 1
	}
	h.node.stMu.Unlock()
	if !claimed {
		t.Fatal("the send reached Node before its claim's state frame")
	}
	send(t, h.up, envelope{Type: "__alma_go", Op: "claim_end", ClaimID: env.ClaimID, Outcome: "turn", Seq: 1})
	h.waitState(t, "ack 1, released", func(f genregFrame) bool { _, ok := f.Threads["th2"]; return f.Ack == 1 && !ok })
}

// TestMirrorSteerSync: a connect's sync replaces the queues and the gids.
func TestMirrorSteerSync(t *testing.T) {
	h := newCtlHarness(t)
	send(t, h.up, envelope{Type: "__alma_go", Op: "gen", Action: "sync", IDs: []string{"a", "b"}, Gids: []uint64{1, 2}, Seq: 1})
	send(t, h.up, envelope{Type: "__alma_go", Op: "steer", Action: "sync", Queues: map[string][]string{"a": {"x"}}, Seq: 2})
	f := h.waitState(t, "ack 2", func(f genregFrame) bool { return f.Ack == 2 })
	want := map[string]genreg.ThreadState{
		"a": {Running: true, Owner: genreg.OwnerNode, Gid: 1, Steers: []string{"x"}},
		"b": {Running: true, Owner: genreg.OwnerNode, Gid: 2},
	}
	if !reflect.DeepEqual(f.Threads, want) {
		t.Fatalf("state: %+v", f.Threads)
	}
	if got := h.gen.Steers("a"); !reflect.DeepEqual(got, []string{"x"}) {
		t.Fatalf("Steers(a) = %v", got)
	}
}

// TestMirrorSteerBodies (B30): a steer set's and a sync's bodies reach the
// registry verbatim, aligned with the ids; the state frame carries ids only.
func TestMirrorSteerBodies(t *testing.T) {
	h := newCtlHarness(t)
	body := `{"id":"s1","role":"user","parts":[{"type":"text","text":"a <b> &  "}]}`
	send(t, h.up, envelope{Type: "__alma_go", Op: "steer", Action: "set", ThreadID: "th1", IDs: []string{"s1"}, Msgs: []json.RawMessage{json.RawMessage(body)}, Seq: 1})
	f := h.waitState(t, "ack 1", func(f genregFrame) bool { return f.Ack == 1 })
	if want := (genreg.ThreadState{Steers: []string{"s1"}}); !reflect.DeepEqual(f.Threads["th1"], want) {
		t.Fatalf("state: %+v", f.Threads["th1"])
	}
	ids, bodies := h.gen.SteerSnapshot("th1")
	if !reflect.DeepEqual(ids, []string{"s1"}) || len(bodies) != 1 {
		t.Fatalf("snapshot: %v %d", ids, len(bodies))
	}
	var got, want any
	if json.Unmarshal(bodies[0], &got) != nil || json.Unmarshal([]byte(body), &want) != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("body: %s", bodies[0])
	}
	// A set above Node's cap comes with ids only: no bodies kept.
	send(t, h.up, envelope{Type: "__alma_go", Op: "steer", Action: "set", ThreadID: "th1", IDs: []string{"s1", "s2"}, Seq: 2})
	h.waitState(t, "ack 2", func(f genregFrame) bool { return f.Ack == 2 })
	if _, bodies := h.gen.SteerSnapshot("th1"); bodies != nil {
		t.Fatalf("stale bodies kept: %s", bodies)
	}
	send(t, h.up, envelope{Type: "__alma_go", Op: "steer", Action: "sync", Queues: map[string][]string{"a": {"x"}}, Bodies: map[string][]json.RawMessage{"a": {json.RawMessage(`{"id":"x"}`)}}, Seq: 3})
	h.waitState(t, "ack 3", func(f genregFrame) bool { return f.Ack == 3 })
	if _, bodies := h.gen.SteerSnapshot("a"); len(bodies) != 1 || string(bodies[0]) != `{"id":"x"}` {
		t.Fatalf("sync bodies: %s", bodies)
	}
	if ids, _ := h.gen.SteerSnapshot("th1"); ids != nil {
		t.Fatalf("sync kept th1: %v", ids)
	}
}
