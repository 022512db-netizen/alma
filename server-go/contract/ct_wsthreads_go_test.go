//go:build contract

package contract

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// /ws/threads as a socket: what each client sees, apart from what a turn
// does. The Go server owns these sockets and relays Node's turns over one
// bridge connection (internal/threads), so per-client replies, the
// connect-time snapshot and the fan-out order are part of the contract.

// route: WS /ws/threads
func TestWsThreadsSnapshotIsTheFirstFrame(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	ws.waitFor(0, 5*time.Second, "first frame", func(map[string]any) bool { return true })
	if first := ws.since(0)[0]; first["type"] != "generating_snapshot" {
		t.Fatalf("first frame = %v", first)
	}
	// Broadcasts follow the snapshot.
	mark := ws.mark()
	id := str(ctThread(t, c, nil)["id"])
	ws.waitFor(mark, 5*time.Second, "thread_created", threadEvent("thread_created", id))
}

func TestWsThreadsErrorReplyGoesOnlyToTheSender(t *testing.T) {
	c := newClient(t)
	a := wsDial(t, "/ws/threads")
	b := wsDial(t, "/ws/threads")
	a.waitFor(0, 5*time.Second, "snapshot a", isType("generating_snapshot"))
	b.waitFor(0, 5*time.Second, "snapshot b", isType("generating_snapshot"))

	markA, markB := a.mark(), b.mark()
	tfSendRaw(t, a, "not json {")
	a.waitFor(markA, 5*time.Second, "error reply", isType("error"))
	// A broadcast after the reply: b gets it, and nothing before it.
	id := str(ctThread(t, c, nil)["id"])
	a.waitFor(markA, 5*time.Second, "thread_created on a", threadEvent("thread_created", id))
	b.waitFor(markB, 5*time.Second, "thread_created on b", threadEvent("thread_created", id))
	for _, m := range b.since(markB) {
		if m["type"] == "error" {
			t.Fatalf("the other client got the error reply: %v", m)
		}
	}
	// The error reply came before the broadcast on the sender.
	evs := a.since(markA)
	if indexOf(evs, 0, isType("error")) > indexOf(evs, 0, threadEvent("thread_created", id)) {
		t.Fatalf("sender order %v", evTypes(evs))
	}
}

func TestWsThreadsTurnFansOutInTheSameOrder(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	a := wsDial(t, "/ws/threads")
	b := wsDial(t, "/ws/threads")
	b.waitFor(0, 5*time.Second, "snapshot b", isType("generating_snapshot"))
	llm.On(tfStream("ct-fanout"), mockllm.Reply{Text: "one two three four five", Delay: 5 * time.Millisecond})

	markB := b.mark()
	evsA := turnEvents(t, a, generate(t, a, tid, model, "ct-fanout"), tid)
	evsB := turnEvents(t, b, markB, tid)
	if !tfEq(evTypes(evsA), evTypes(evsB)) {
		t.Fatalf("sender saw %v\nother saw %v", evTypes(evsA), evTypes(evsB))
	}
	if indexOf(evsB, 0, isType("generation_completed")) < 0 {
		t.Fatalf("other client: no generation_completed in %v", evTypes(evsB))
	}
}

func TestWsThreadsTurnOutlivesTheSenderSocket(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	a := wsDial(t, "/ws/threads")
	b := wsDial(t, "/ws/threads")
	b.waitFor(0, 5*time.Second, "snapshot b", isType("generating_snapshot"))
	llm.On(tfStream("ct-outlive"), mockllm.Reply{Text: "slow words keep coming after the sender left", Delay: 40 * time.Millisecond})

	markB := b.mark()
	generate(t, a, tid, model, "ct-outlive")
	b.waitFor(markB, 15*time.Second, "turn start", func(m map[string]any) bool {
		return threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == true
	})
	a.conn.CloseNow()
	evs := turnEvents(t, b, markB, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete after the sender left: %v", evTypes(evs))
	}
	tfIdle(t, c, tid)
	if ids, _ := tfRows(t, c, tid); len(ids) != 2 {
		t.Fatalf("rows %v", ids)
	}
}

// A socket that has connected is registered: a write made right after
// the handshake reaches it (no window where its broadcasts are lost).
func TestWsThreadsBroadcastRightAfterConnect(t *testing.T) {
	c := newClient(t)
	for i := 0; i < 20; i++ {
		ws := wsDial(t, "/ws/threads")
		id := str(ctThread(t, c, nil)["id"])
		ws.waitFor(0, 5*time.Second, "thread_created", threadEvent("thread_created", id))
		ws.conn.CloseNow()
	}
}
