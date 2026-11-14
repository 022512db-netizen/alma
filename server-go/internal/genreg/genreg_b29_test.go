package genreg

import (
	"reflect"
	"testing"
)

// TestStateClaimIDs (B29): the state names each thread's claims, sorted, so
// Node can take out the ones its unacked claim_end frames release.
func TestStateClaimIDs(t *testing.T) {
	var r Registry
	r.Claim("t1", "c9", DecisionTurn)
	r.Claim("t1", "c10", DecisionFold)
	r.Claim("t2", "c3", DecisionSupersede)
	st := r.State()
	if got := st.Threads["t1"].ClaimIDs; !reflect.DeepEqual(got, []string{"c10", "c9"}) {
		t.Fatalf("t1 claim ids = %v", got)
	}
	if st.Threads["t1"].Claims != 2 || st.Threads["t2"].Claims != 1 {
		t.Fatalf("claim counts: %+v", st.Threads)
	}
	r.Release("c10", "turn")
	if got := r.State().Threads["t1"].ClaimIDs; !reflect.DeepEqual(got, []string{"c9"}) {
		t.Fatalf("after release: %v", got)
	}
	r.Release("c9", "turn")
	if _, ok := r.State().Threads["t1"]; ok {
		t.Fatalf("a thread with no claim left is still in the state: %+v", r.State().Threads["t1"])
	}
}

// TestGoOwnGen (B29): turn_run hands the entry to Go only for the
// generation Node's set registered.
func TestGoOwnGen(t *testing.T) {
	var r Registry
	if r.GoOwnGen("t1", "u1", 4) {
		t.Fatal("owned a thread with no entry")
	}
	r.NodeSetGen("t1", 4)
	if r.GoOwnGen("t1", "u1", 5) {
		t.Fatal("owned another generation's entry")
	}
	if e, _ := r.Get("t1"); e.Owner != OwnerNode {
		t.Fatalf("a refused turn_run changed the owner: %+v", e)
	}
	if !r.GoOwnGen("t1", "u1", 4) {
		t.Fatal("refused the set's own generation")
	}
	if turn, ok := r.GoTurn("t1"); !ok || turn != "u1" {
		t.Fatalf("GoTurn = %q %v", turn, ok)
	}
	// gid 0 (an older Node): GoOwn.
	r.NodeSetGen("t2", 9)
	if !r.GoOwnGen("t2", "u2", 0) {
		t.Fatal("gid 0 did not fall back to GoOwn")
	}
}
