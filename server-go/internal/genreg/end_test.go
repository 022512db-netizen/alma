package genreg

import "testing"

// Lifecycle endgame F3: a Go turn's end deletes only its own entry.
func TestEndGoTurn(t *testing.T) {
	var r Registry
	notified := 0
	r.OnChange = func() { notified++ }
	r.NodeSetGen("t1", 7)
	if !r.GoOwnGen("t1", "turn-a", 7) {
		t.Fatal("GoOwnGen")
	}
	if _, ok := r.EndGoTurn("t1", "turn-b"); ok {
		t.Fatal("another turn's end deleted the entry")
	}
	gid, ok := r.EndGoTurn("t1", "turn-a")
	if !ok || gid != 7 {
		t.Fatalf("EndGoTurn = %d, %v; want 7, true", gid, ok)
	}
	if r.Running("t1") || notified != 1 {
		t.Fatalf("running %v, notified %d", r.Running("t1"), notified)
	}
	// Node's own delete frame after it finds nothing.
	r.NodeDelete("t1")
	// A newer generation Node set is not the turn's.
	r.NodeSetGen("t1", 8)
	if _, ok := r.EndGoTurn("t1", "turn-a"); ok || !r.Running("t1") {
		t.Fatal("a newer generation was deleted")
	}
	if _, ok := r.EndGoTurn("", "turn-a"); ok {
		t.Fatal("empty thread")
	}
}
