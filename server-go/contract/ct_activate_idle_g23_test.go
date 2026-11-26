//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestCtActivateIdleG23: POST /api/threads/:id/activate answers as Node's
// ({"success":true}; an unknown thread a 404) in every mode. A lazy go
// server with no plugin wakes no Node for it, and once Node is up it is
// handed the last thread activated meanwhile (threads-rt set-active). Run
// alone on a fresh lazy server Node never starts before the wake:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtActivateIdleG23$' sh scripts/contract.sh go
func TestCtActivateIdleG23(t *testing.T) {
	c := newClient(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	readLog := func() string {
		b, _ := os.ReadFile(logf)
		return string(b)
	}
	woke := strings.Count(readLog(), "[GoLazy] wake")
	a := str(ctThread(t, c, nil)["id"])
	b := str(ctThread(t, c, nil)["id"])
	for _, id := range []string{a, b} {
		if got := string(c.post("/api/threads/"+esc(id)+"/activate", nil).Want(200).Body); got != `{"success":true}` {
			t.Fatalf("activate %s: %s", id, got)
		}
	}
	if got := string(c.post("/api/threads/ct-g23-nope/activate", nil).Want(404).Body); got != `{"error":"Thread not found"}` {
		t.Fatalf("activate unknown: %s", got)
	}
	if lazy {
		if w := strings.Count(readLog(), "[GoLazy] wake"); w != woke {
			t.Errorf("lazy: %d Node wake(s) for the activations", w-woke)
		}
	}
	if !fresh {
		return
	}
	g21NoNode(t, logf, "activate")
	if !strings.Contains(readLog(), "activate thread "+b+" in Go") {
		t.Fatalf("fresh: the activations were not Go's")
	}
	ctG22WakeNode(c)
	want := "activate: thread " + b + " handed to Node"
	for end := time.Now().Add(10 * time.Second); !strings.Contains(readLog(), want); {
		if time.Now().After(end) {
			t.Fatalf("fresh: Node was not handed thread %s", b)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Node's from now on.
	inGo := strings.Count(readLog(), "in Go (Node idle, no plugin)")
	c.post("/api/threads/"+esc(a)+"/activate", nil).Want(200)
	if strings.Count(readLog(), "in Go (Node idle, no plugin)") != inGo {
		t.Fatalf("fresh: an activation after the hand-over stayed in Go")
	}
}
