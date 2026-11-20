package genreg

import "testing"

// TestReserveCreate (lifecycle endgame F1): Go mints ids above Node's
// counter; Node's create applies the reservation it names.
func TestReserveCreate(t *testing.T) {
	var r Registry
	r.Claim("t1", "c1", DecisionTurn)
	g1 := r.Reserve("t1", "c1")
	g2 := r.Reserve("t2", "")
	if !IsGoGid(g1) || g2 != g1+1 || IsGoGid(GoGidBase) || IsGoGid(5) {
		t.Fatalf("ids %d %d", g1, g2)
	}
	if r.Reserve("", "c") != 0 {
		t.Fatal("no thread: no id")
	}
	if !r.Create("t1", g1) {
		t.Fatal("create of the reservation")
	}
	if e, ok := r.Get("t1"); !ok || e.Gid != g1 || e.Owner != OwnerNode {
		t.Fatalf("entry %+v %v", e, ok)
	}
	if r.Reserved(g1) {
		t.Fatal("created: no longer reserved")
	}
	// Created on another thread than reserved: applied, not ok.
	if r.Create("t3", g2) {
		t.Fatal("thread mismatch")
	}
	if e, _ := r.Get("t3"); e.Gid != g2 {
		t.Fatalf("mismatch still applied: %+v", e)
	}
	// Twice: the second is no reservation.
	if r.Create("t1", g1) {
		t.Fatal("second create")
	}
	if r.Create("t1", 0) || r.Create("", g1) {
		t.Fatal("empty")
	}
}

// TestReserveOutlivesClaim: a reservation outlives its claim (a turn Node
// queued makes its controller after claim_end); Reset drops all.
func TestReserveOutlivesClaim(t *testing.T) {
	var r Registry
	r.Claim("t1", "c1", DecisionTurn)
	g := r.Reserve("t1", "c1")
	r.Release("c1", "turn")
	if !r.Reserved(g) || !r.Create("t1", g) {
		t.Fatal("create after claim_end")
	}
	h := r.Reserve("t1", "")
	r.Reset()
	if r.Reserved(h) {
		t.Fatal("reset")
	}
	// Ids keep rising across a reset (Node's assigned set refuses a reuse).
	if n := r.Reserve("t1", ""); n <= h {
		t.Fatalf("after reset %d <= %d", n, h)
	}
}

// TestReserveBounded: unconsumed reservations stay bounded.
func TestReserveBounded(t *testing.T) {
	var r Registry
	first := r.Reserve("t", "")
	for i := 0; i < 3*maxReservations; i++ {
		r.Reserve("t", "")
	}
	r.mu.Lock()
	n := len(r.reserved)
	r.mu.Unlock()
	if n > 2*maxReservations || r.Reserved(first) {
		t.Fatalf("%d reservations, first kept %v", n, r.Reserved(first))
	}
}
