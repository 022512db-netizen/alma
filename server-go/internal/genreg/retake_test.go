package genreg

import "testing"

func TestRetakeMovesTheTurn(t *testing.T) {
	var r Registry
	notified := 0
	r.OnChange = func() { notified++ }
	r.NodeSetGen("th", 7)
	if !r.GoOwnGen("th", "t1", 7) || !r.MarkLocal("th", "t1") {
		t.Fatal("setup")
	}
	if r.Retake("th", "t0", "t2") {
		t.Fatal("retook another turn's entry")
	}
	if !r.Retake("th", "t1", "t2") {
		t.Fatal("refused")
	}
	e, _ := r.Get("th")
	if e.Owner != OwnerGo || e.TurnID != "t2" || e.Gid != 7 {
		t.Fatalf("entry %+v", e)
	}
	if !r.Local("th") {
		t.Fatal("the Node-less mark was lost")
	}
	if notified != 1 {
		t.Fatalf("notified %d", notified)
	}
	r.EndGo("th", "t1")
	if e, _ := r.Get("th"); e.TurnID != "t2" {
		t.Fatal("the old turn's end touched the new turn's entry")
	}
	if _, ok := r.EndGoTurn("th", "t2"); !ok || r.Running("th") {
		t.Fatal("the new turn does not own its end")
	}
	if r.Retake("th", "t2", "t3") {
		t.Fatal("retook an ended generation")
	}
}

// TestRetakeStopOfTheOldTurn: a stop that resolved the thread's turn before
// a retake (it names the old attempt) ends the attempt holding the
// generation now; another thread's or a newer generation's entry stays.
func TestRetakeStopOfTheOldTurn(t *testing.T) {
	var r Registry
	r.NodeSetGen("th", 3)
	if !r.GoOwnGen("th", "t1", 3) || !r.Retake("th", "t1", "t2") || !r.Retake("th", "t2", "t3") {
		t.Fatal("setup")
	}
	if _, ok := r.EndGoTurn("th", "tx"); ok {
		t.Fatal("ended by a turn that never held it")
	}
	if gid, ok := r.EndGoTurn("th", "t1"); !ok || gid != 3 || r.Running("th") {
		t.Fatalf("the old attempt's stop did not end the retry: %d %v", gid, ok)
	}
	r.NodeSetGen("th", 4)
	if !r.GoOwnGen("th", "u1", 4) {
		t.Fatal("setup 2")
	}
	if _, ok := r.EndGoTurn("th", "t1"); ok || !r.Running("th") {
		t.Fatal("a stale stop ended a newer generation")
	}
}
