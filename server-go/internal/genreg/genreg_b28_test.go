package genreg

import (
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

func TestSteerQueue(t *testing.T) {
	var r Registry
	if r.Steers("t1") != nil {
		t.Fatal("empty registry has a queue")
	}
	r.SteerSet("t1", []string{"a"})
	r.SteerSet("t1", []string{"a", "b"})
	got := r.Steers("t1")
	if !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("Steers = %v", got)
	}
	got[0] = "x" // a copy
	if r.Steers("t1")[0] != "a" {
		t.Fatal("Steers returned the registry's slice")
	}
	r.SteerSet("t1", nil)
	if r.Steers("t1") != nil {
		t.Fatal("an empty set kept the queue")
	}
	r.SteerSet("t1", []string{"a"})
	r.SteerSet("t2", []string{"b"})
	r.SteerDelete("t1")
	if r.Steers("t1") != nil || r.Steers("t2") == nil {
		t.Fatal("SteerDelete touched the wrong queue")
	}
	r.SteerSync(map[string][]string{"t3": {"c", "d"}, "t4": nil})
	if r.Steers("t2") != nil || !reflect.DeepEqual(r.Steers("t3"), []string{"c", "d"}) {
		t.Fatalf("SteerSync: t2 %v t3 %v", r.Steers("t2"), r.Steers("t3"))
	}
	if _, ok := r.State().Threads["t4"]; ok {
		t.Fatal("an empty synced queue is in the state")
	}
	r.SteerClear()
	if r.Steers("t3") != nil {
		t.Fatal("SteerClear kept a queue")
	}
	// The registry's clear is activeGenerations', not the queue's.
	r.SteerSet("t5", []string{"e"})
	r.NodeClear()
	if r.Steers("t5") == nil {
		t.Fatal("NodeClear dropped a steering queue")
	}
	r.Reset()
	if r.Steers("t5") != nil {
		t.Fatal("Reset kept a steering queue")
	}
}

func TestStateAndGids(t *testing.T) {
	var r Registry
	r.NodeSetGen("t1", 7)
	r.GoOwn("t1", "u1")
	r.Claim("t2", "c1", DecisionTurn)
	r.SteerSet("t1", []string{"s1"})
	r.Ack(3)
	r.Ack(2) // never goes back
	st := r.State()
	want := State{Ack: 3, Threads: map[string]ThreadState{
		"t1": {Running: true, Owner: OwnerGo, TurnID: "u1", Gid: 7, Steers: []string{"s1"}},
		"t2": {Claims: 1, ClaimIDs: []string{"c1"}},
	}}
	if !reflect.DeepEqual(st, want) {
		t.Fatalf("State = %+v\nwant %+v", st, want)
	}
	// The Go turn's end hands the entry back with its gid.
	r.EndGo("t1", "u1")
	if e, _ := r.Get("t1"); e.Owner != OwnerNode || e.Gid != 7 {
		t.Fatalf("after EndGo: %+v", e)
	}
	// A sync keeps an owner only for the same generation.
	r.GoOwn("t1", "u2")
	r.NodeSyncGen([]string{"t1", "t3"}, []uint64{7, 9})
	if e, _ := r.Get("t1"); e.Owner != OwnerGo || e.Gid != 7 {
		t.Fatalf("sync of the same generation: %+v", e)
	}
	r.NodeSyncGen([]string{"t1"}, []uint64{8})
	if e, _ := r.Get("t1"); e.Owner != OwnerNode || e.Gid != 8 {
		t.Fatalf("sync of a new generation kept the old owner: %+v", e)
	}
	r.Reset()
	if st := r.State(); st.Ack != 0 || len(st.Threads) != 0 {
		t.Fatalf("Reset kept state: %+v", st)
	}
}

// TestOnChange: Go's own changes and acks notify; Node's frames notify only
// through Ack (once per frame, after it is applied).
func TestOnChange(t *testing.T) {
	var r Registry
	var n atomic.Int64
	r.OnChange = func() { n.Add(1) }
	r.NodeSetGen("t1", 1)
	r.GoOwn("t1", "u1")
	r.SteerSet("t1", []string{"a"})
	r.NodeDelete("t2")
	if n.Load() != 0 {
		t.Fatalf("Node-frame mutators notified %d times", n.Load())
	}
	r.Ack(1)
	r.Claim("t1", "c1", DecisionFold)
	r.Release("c1", "turn")
	r.Release("c1", "turn") // unknown: no change
	r.EndGo("t1", "other")  // not the owner: no change
	r.EndGo("t1", "u1")
	if n.Load() != 4 {
		t.Fatalf("notified %d times, want 4", n.Load())
	}
	// OnChange may read the registry (it runs outside the lock).
	r.OnChange = func() { _ = r.State() }
	r.Ack(2)
}

func TestStateConcurrent(t *testing.T) {
	var r Registry
	var wg sync.WaitGroup
	r.OnChange = func() { _ = r.State() }
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			th := "t" + strconv.Itoa(i%3)
			for j := 0; j < 200; j++ {
				r.NodeSetGen(th, uint64(j))
				r.SteerSet(th, []string{strconv.Itoa(j)})
				r.Claim(th, th+strconv.Itoa(i)+"-"+strconv.Itoa(j), DecisionTurn)
				r.Ack(uint64(j))
				r.Release(th+strconv.Itoa(i)+"-"+strconv.Itoa(j), "x")
				_ = r.Steers(th)
				r.SteerDelete(th)
				r.NodeDelete(th)
			}
		}(i)
	}
	wg.Wait()
	if st := r.State(); len(st.Threads) != 0 || st.Ack != 199 {
		t.Fatalf("after the race: %+v", st)
	}
}
