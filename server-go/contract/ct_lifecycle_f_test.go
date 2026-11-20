//go:build contract

package contract

import (
	"os"
	"testing"
	"time"
)

// Lifecycle endgame (server-go/PLAN.md "Lifecycle endgame"): a Go turn's
// generation is Go's. F1: Go mints the generation id with the send it
// claims (and with a Go retry's reset); Node's controller takes it, and its
// set reaches Go as gen create. The goldens of the turn paths are unchanged:
// these checks only read the log.

// lifecycleF1InGo: Go mints a Go turn's generation.
func lifecycleF1InGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_CREATE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// lifecycleD1InGo: a Go turn's retry runs in Go (turns.Runner's runRetry).
func lifecycleD1InGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_TURN_RETRY") != "1" && os.Getenv("ALMA_NODE_TURN_FINISH") != "1"
}

// lifecycleF1Check: the thread's generations Go created from its
// reservations since from — want of them with F1 on, none with it off.
func lifecycleF1Check(t *testing.T, from int, tid string, want int) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	needles := []string{"[genreg] thread " + tid + ": generation ", " created from Go's reservation"}
	if lifecycleF1InGo() {
		eventually(t, 10*time.Second, "generation created from Go's reservation", func() bool { return b27Count(t, from, needles...) == want })
		time.Sleep(200 * time.Millisecond)
		if k := b27Count(t, from, needles...); k != want {
			t.Errorf("thread %s: %d generation(s) created from Go's reservation, want %d", tid, k, want)
		}
	} else if k := b27Count(t, from, needles...); k != 0 {
		t.Errorf("thread %s: %d generation(s) created from Go's reservation with F1 off", tid, k)
	}
}

// lifecycleF2InGo: Go aborts a Go generation by frame (F2).
func lifecycleF2InGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_ABORT") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// lifecycleF2Check: the Go-served kind ("stop", "supersede") of thread tid's
// go turn went to Node as Go's abort frame (F2 on), or over
// /turn/tool-context/close (F2 off: no frame line, Go or Node).
func lifecycleF2Check(t *testing.T, from int, tid, kind, goTurn string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	goNeedles := []string{"[genctl] thread " + tid + ": " + kind + " of go turn " + goTurn + ": generation ", " aborted by Go's frame"}
	nodeNeedles := []string{"[GoTurn] turn " + goTurn + ": generation ", " aborted from Go's frame (" + kind + ")"}
	if lifecycleF2InGo() {
		eventually(t, 10*time.Second, kind+" aborted by Go's frame", func() bool {
			return b27Count(t, from, goNeedles...) == 1 && b27Count(t, from, nodeNeedles...) == 1
		})
		return
	}
	if k := b27Count(t, from, goNeedles...) + b27Count(t, from, nodeNeedles...); k != 0 {
		t.Errorf("thread %s: %d %s line(s) aborted by Go's frame with F2 off", tid, k, kind)
	}
}
