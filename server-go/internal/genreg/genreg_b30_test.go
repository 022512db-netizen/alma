package genreg

import (
	"encoding/json"
	"strconv"
	"sync"
	"testing"
	"time"
)

func raws(ss ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(ss))
	for i, s := range ss {
		out[i] = json.RawMessage(s)
	}
	return out
}

// TestSteerBodies: the bodies are kept only when they line up with the ids,
// and a set without them drops the old ones (never stale).
func TestSteerBodies(t *testing.T) {
	var r Registry
	r.SteerSetBodies("t1", []string{"a", "b"}, raws(`{"id":"a"}`, `{"id":"b"}`))
	ids, b := r.SteerSnapshot("t1")
	if len(ids) != 2 || len(b) != 2 || string(b[1]) != `{"id":"b"}` {
		t.Fatalf("snapshot: %v %s", ids, b)
	}
	// The snapshot is a copy.
	b[0][2] = 'X'
	if _, b2 := r.SteerSnapshot("t1"); string(b2[0]) != `{"id":"a"}` {
		t.Fatalf("snapshot aliases the registry: %s", b2[0])
	}
	// A set without bodies (a frame above the cap) drops them.
	r.SteerSet("t1", []string{"a", "b", "c"})
	if ids, b := r.SteerSnapshot("t1"); len(ids) != 3 || b != nil {
		t.Fatalf("set without bodies: %v %s", ids, b)
	}
	// A count that does not line up is not kept.
	r.SteerSetBodies("t1", []string{"a"}, raws(`{}`, `{}`))
	if _, b := r.SteerSnapshot("t1"); b != nil {
		t.Fatalf("misaligned bodies kept: %s", b)
	}
	r.SteerSetBodies("t1", []string{"a"}, raws(``))
	if _, b := r.SteerSnapshot("t1"); b != nil {
		t.Fatalf("empty body kept: %s", b)
	}
	r.SteerSetBodies("t1", []string{"a"}, raws(`{"id":"a"}`))
	r.SteerDelete("t1")
	if ids, b := r.SteerSnapshot("t1"); ids != nil || b != nil {
		t.Fatalf("after delete: %v %s", ids, b)
	}
	r.SteerSyncBodies(map[string][]string{"t2": {"x"}, "t3": {"y"}}, map[string][]json.RawMessage{"t2": raws(`{"id":"x"}`)})
	if _, b := r.SteerSnapshot("t2"); len(b) != 1 {
		t.Fatalf("sync t2 bodies: %s", b)
	}
	if ids, b := r.SteerSnapshot("t3"); len(ids) != 1 || b != nil {
		t.Fatalf("sync t3: %v %s", ids, b)
	}
	r.SteerClear()
	if ids, _ := r.SteerSnapshot("t2"); ids != nil {
		t.Fatalf("after clear: %v", ids)
	}
	r.SteerSetBodies("t4", []string{"z"}, raws(`{}`))
	r.Reset()
	if ids, b := r.SteerSnapshot("t4"); ids != nil || b != nil {
		t.Fatalf("after reset: %v %s", ids, b)
	}
}

// TestBeginWrite: a busy thread refuses the write; an open write makes a
// claimed send wait; the end releases it once.
func TestBeginWrite(t *testing.T) {
	var r Registry
	r.NodeSet("run")
	if _, ok := r.BeginWrite("run"); ok {
		t.Fatal("write on a running thread")
	}
	r.Claim("cl", "c1", DecisionTurn)
	if _, ok := r.BeginWrite("cl"); ok {
		t.Fatal("write on a claimed thread")
	}
	end, ok := r.BeginWrite("idle")
	if !ok || !r.Writing("idle") {
		t.Fatal("no write on an idle thread")
	}
	end2, ok := r.BeginWrite("idle")
	if !ok {
		t.Fatal("second write refused")
	}
	// A claim taken while the write is open: the thread is Busy now, and
	// the send waits for the write.
	r.Claim("idle", "c2", DecisionTurn)
	if _, ok := r.BeginWrite("idle"); ok {
		t.Fatal("write after a claim")
	}
	waited := make(chan bool, 1)
	go func() {
		_, done := r.WaitWrites("idle", 5*time.Second)
		waited <- done
	}()
	end()
	end() // idempotent
	select {
	case <-waited:
		t.Fatal("the wait ended with a write still open")
	case <-time.After(30 * time.Millisecond):
	}
	end2()
	select {
	case done := <-waited:
		if !done {
			t.Fatal("wait timed out")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the wait did not end")
	}
	if r.Writing("idle") {
		t.Fatal("still writing")
	}
	// No write: no wait.
	if d, ok := r.WaitWrites("other", time.Second); !ok || d > 100*time.Millisecond {
		t.Fatalf("wait without a write: %v %v", d, ok)
	}
	// The timeout bounds the wait.
	end3, _ := r.BeginWrite("slow")
	if _, ok := r.WaitWrites("slow", 20*time.Millisecond); ok {
		t.Fatal("timed-out wait reported done")
	}
	end3()
}

// TestBeginWriteRace: writes, claims and waits on the same threads, run
// under -race; every gate ends closed.
func TestBeginWriteRace(t *testing.T) {
	var r Registry
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		th := "t" + strconv.Itoa(i%3)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if end, ok := r.BeginWrite(th); ok {
					end()
				}
			}
		}()
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				id := "c" + strconv.Itoa(i) + "-" + strconv.Itoa(j)
				r.Claim(th, id, DecisionTurn)
				r.WaitWrites(th, time.Second)
				r.Release(id, "test")
			}
		}(i)
	}
	wg.Wait()
	for i := 0; i < 3; i++ {
		if r.Writing("t"+strconv.Itoa(i)) || r.Busy("t"+strconv.Itoa(i)) {
			t.Fatalf("t%d left open", i)
		}
	}
}

// TestSteerAdoptBody (G4b): Go's own body of a steer it wrote completes a
// queue whose set came without bodies; never a queue it does not complete.
func TestSteerAdoptBody(t *testing.T) {
	r := &Registry{}
	body := json.RawMessage(`{"id":"s1","role":"user","parts":[]}`)
	if r.SteerAdoptBody("t", "s1", body) {
		t.Fatal("adopted with no queue")
	}
	r.SteerSet("t", []string{"s0", "s1"})
	if r.SteerAdoptBody("t", "s1", body) {
		t.Fatal("adopted into a two-steer queue")
	}
	r.SteerSet("t", []string{"s1"})
	if r.SteerAdoptBody("t", "s2", body) {
		t.Fatal("adopted under another id")
	}
	if !r.SteerAdoptBody("t", "s1", body) {
		t.Fatal("not adopted")
	}
	if ids, bodies := r.SteerSnapshot("t"); len(ids) != 1 || len(bodies) != 1 || string(bodies[0]) != string(body) {
		t.Fatalf("snapshot %v %s", ids, bodies)
	}
	if r.SteerAdoptBody("t", "s1", json.RawMessage(`{}`)) {
		t.Fatal("replaced a body the queue had")
	}
	r.SteerSet("t", []string{"s1"})
	if _, bodies := r.SteerSnapshot("t"); bodies != nil {
		t.Fatal("a later set kept the adopted body")
	}
}
