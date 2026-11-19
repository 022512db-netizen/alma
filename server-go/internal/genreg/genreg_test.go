package genreg

import (
	"reflect"
	"strconv"
	"sync"
	"testing"
)

func TestRegistryOwners(t *testing.T) {
	var r Registry
	if r.GoOwn("t1", "u1") {
		t.Fatal("GoOwn on an unregistered thread")
	}
	r.NodeSet("t1")
	r.NodeSet("t2")
	if !r.GoOwn("t1", "u1") {
		t.Fatal("GoOwn on a registered thread failed")
	}
	if id, ok := r.GoTurn("t1"); !ok || id != "u1" {
		t.Fatalf("GoTurn = %q, %v", id, ok)
	}
	if r.GoOwned("t2") || !r.Running("t2") {
		t.Fatal("t2 is Node's")
	}
	// A stale runner's end never takes a newer turn's ownership.
	r.EndGo("t1", "old")
	if !r.GoOwned("t1") {
		t.Fatal("EndGo with another turn id changed the owner")
	}
	r.EndGo("t1", "u1")
	if e, _ := r.Get("t1"); e.Owner != OwnerNode {
		t.Fatalf("after EndGo: %+v", e)
	}
	// A new controller supersedes a Go turn.
	r.GoOwn("t1", "u2")
	r.NodeSet("t1")
	if r.GoOwned("t1") {
		t.Fatal("NodeSet kept the Go owner")
	}
	r.NodeDelete("t2")
	r.NodeDelete("nope")
	if !reflect.DeepEqual(r.Keys(), []string{"t1"}) {
		t.Fatalf("Keys = %v", r.Keys())
	}
	r.NodeClear()
	if len(r.Keys()) != 0 {
		t.Fatal("NodeClear left keys")
	}
}

func TestRegistrySyncAndReset(t *testing.T) {
	var r Registry
	r.NodeSet("a")
	r.NodeSet("b")
	r.GoOwn("a", "ua")
	r.NodeSync([]string{"a", "c", ""})
	if !reflect.DeepEqual(r.Keys(), []string{"a", "c"}) {
		t.Fatalf("Keys after sync = %v", r.Keys())
	}
	if !r.GoOwned("a") || r.GoOwned("c") {
		t.Fatal("sync lost or invented an owner")
	}
	r.NodeSet("d")
	r.GoOwn("d", "ud")
	if got := r.Reset(); !reflect.DeepEqual(got, []string{"ua", "ud"}) {
		t.Fatalf("Reset = %v", got)
	}
	if len(r.Keys()) != 0 {
		t.Fatal("Reset left keys")
	}
}

func TestRegistryConcurrent(t *testing.T) {
	var r Registry
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := "t" + strconv.Itoa(i)
			for j := range 200 {
				r.NodeSet(id)
				r.GoOwn(id, strconv.Itoa(j))
				r.GoTurn(id)
				r.EndGo(id, strconv.Itoa(j))
				r.Keys()
				r.NodeDelete(id)
			}
		}()
	}
	wg.Wait()
	if len(r.Keys()) != 0 {
		t.Fatalf("Keys = %v", r.Keys())
	}
}

// TestClaims (B26): a claim keeps the thread busy until it is released;
// claims of one thread are independent; Reset drops them; Node's clear does not.
func TestClaims(t *testing.T) {
	var r Registry
	if r.Busy("t1") || r.Claimed("t1") {
		t.Fatal("empty registry is busy")
	}
	r.Claim("t1", "c1", DecisionTurn)
	r.Claim("t1", "c2", DecisionFold)
	if !r.Busy("t1") || !r.Claimed("t1") || r.Running("t1") || r.Busy("t2") {
		t.Fatal("claims: Busy/Claimed/Running wrong")
	}
	if th, d, ok := r.Release("c1", "turn"); !ok || th != "t1" || d != DecisionTurn {
		t.Fatalf("Release(c1) = %q %q %v", th, d, ok)
	}
	if !r.Busy("t1") {
		t.Fatal("c2 still holds t1")
	}
	if _, _, ok := r.Release("c1", "turn"); ok {
		t.Fatal("a claim released twice")
	}
	r.NodeClear()
	if !r.Claimed("t1") {
		t.Fatal("Node's clear dropped a claim (only the bridge going down does)")
	}
	r.Release("c2", "fold")
	if r.Busy("t1") {
		t.Fatal("released claims keep t1 busy")
	}
	r.NodeSet("t1")
	if !r.Busy("t1") {
		t.Fatal("a running generation is busy")
	}
	r.Claim("t3", "c3", DecisionSupersede)
	r.Reset()
	if r.Busy("t3") || r.Busy("t1") {
		t.Fatal("Reset kept a claim or an entry")
	}
	r.Claim("", "c4", DecisionTurn)
	r.Claim("t4", "", DecisionTurn)
	if r.Busy("") || r.Busy("t4") {
		t.Fatal("an empty thread or claim id was claimed")
	}
}

func TestClaimsConcurrent(t *testing.T) {
	var r Registry
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := "c" + strconv.Itoa(i)
			r.Claim("t1", id, DecisionTurn)
			_ = r.Busy("t1")
			r.Release(id, "turn")
		}(i)
	}
	wg.Wait()
	if r.Busy("t1") {
		t.Fatal("claims left behind")
	}
}

// B27: Ordered follows a JS Map's key order — a set on a present key keeps
// its place, delete then set moves it to the end, sync takes Node's order.
func TestRegistryOrderedIsMapOrder(t *testing.T) {
	var r Registry
	if got := r.Ordered(); len(got) != 0 {
		t.Fatalf("empty: %v", got)
	}
	r.NodeSet("b")
	r.NodeSet("a")
	r.NodeSet("c")
	r.NodeSet("b")     // present: keeps its place
	r.GoOwn("a", "u1") // owner change: keeps its place
	r.EndGo("a", "u1")
	if got, want := r.Ordered(), []string{"b", "a", "c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Ordered = %v, want %v", got, want)
	}
	r.NodeDelete("b")
	r.NodeSet("b") // a new key: last
	if got, want := r.Ordered(), []string{"a", "c", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after delete+set: %v, want %v", got, want)
	}
	r.GoOwn("c", "u2")
	r.NodeSync([]string{"z", "c", "a", "z"})
	if got, want := r.Ordered(), []string{"z", "c", "a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after sync: %v, want %v", got, want)
	}
	if !r.GoOwned("c") {
		t.Fatal("sync dropped c's Go owner")
	}
	r.NodeSet("y")
	if got, want := r.Ordered(), []string{"z", "c", "a", "y"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after sync+set: %v, want %v", got, want)
	}
	r.NodeClear()
	r.NodeSet("q")
	if got, want := r.Ordered(), []string{"q"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after clear: %v, want %v", got, want)
	}
	r.Reset()
	if got := r.Ordered(); len(got) != 0 {
		t.Fatalf("after reset: %v", got)
	}
}

// TestClaimIdle (go-bridge(goal-continue)): a turn claim taken only while
// the thread is neither running nor claimed.
func TestClaimIdle(t *testing.T) {
	var r Registry
	if !r.ClaimIdle("t1", "c1") || !r.Claimed("t1") {
		t.Fatal("an idle thread was not claimed")
	}
	if r.ClaimIdle("t1", "c2") {
		t.Fatal("a claimed thread was claimed again")
	}
	if th, d, ok := r.Release("c1", "turn"); !ok || th != "t1" || d != DecisionTurn {
		t.Fatalf("Release(c1) = %q %q %v", th, d, ok)
	}
	r.NodeSet("t1")
	if r.ClaimIdle("t1", "c3") || r.Claimed("t1") {
		t.Fatal("a running thread was claimed")
	}
	if r.ClaimIdle("", "c4") || r.ClaimIdle("t2", "") {
		t.Fatal("an empty thread or claim id was claimed")
	}
}
