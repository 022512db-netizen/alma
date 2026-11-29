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

// lifecycleF3InGo: Go deletes a Go turn's generation at the end state Go
// writes (F3; endInGo: D2, or D4 for an error end).
func lifecycleF3InGo(endInGo bool) bool {
	return endInGo && lifecycleF1InGo() && os.Getenv("ALMA_NODE_GEN_DELETE") != "1"
}

// lifecycleF3Check: thread tid's generation ended in Go — Go's registry
// deleted it and Node's mirror its controller on Go's frame, once — with F3
// on; neither, and Node's own delete, with it off. Node never had to delete
// at the end state for want of Go's frame.
func lifecycleF3Check(t *testing.T, from int, tid string, endInGo bool) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	goNeedles := []string{"[genreg] thread " + tid + ": go turn ", " ended in Go (generation "}
	nodeNeedles := []string{"[GoTurn] thread " + tid + ": generation ", " deleted from Go's frame"}
	if lifecycleF3InGo(endInGo) {
		eventually(t, 10*time.Second, "generation deleted by Go", func() bool {
			return b27Count(t, from, goNeedles...) == 1 && b27Count(t, from, nodeNeedles...) == 1
		})
	} else if k := b27Count(t, from, goNeedles...) + b27Count(t, from, nodeNeedles...); k != 0 {
		t.Errorf("thread %s: %d generation delete line(s) by Go with F3 off", tid, k)
	}
	if k := b27Count(t, from, "(thread "+tid+"): Go's delete frame did not come"); k != 0 {
		t.Errorf("thread %s: Node deleted %d generation(s) for want of Go's frame", tid, k)
	}
	if k := b27Count(t, from, "[GoTurn] thread "+tid+": Go's delete of generation "); k != 0 {
		t.Errorf("thread %s: %d delete frame(s) from Go found another generation", tid, k)
	}
}

// lifecycleF4InGo: Go pushes a Go turn's finish and end state (F4).
func lifecycleF4InGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_FINISH_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// lifecycleF4Check: the one Go turn since from finished by push — one
// finish, and one end state when Go wrote it — with F4 on; neither with it
// off.
func lifecycleF4Check(t *testing.T, from int, endInGo bool) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	fin, end := "finish pushed by Go", "end state pushed by Go"
	if lifecycleF4InGo() {
		wantEnd := 0
		if endInGo {
			wantEnd = 1
		}
		eventually(t, 10*time.Second, "finish pushed by Go", func() bool {
			return b27Count(t, from, fin) == 1 && b27Count(t, from, end) == wantEnd
		})
	} else if k := b27Count(t, from, fin) + b27Count(t, from, end); k != 0 {
		t.Errorf("%d pushed finish / end state line(s) with F4 off", k)
	}
}

func lifecycleF5InGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_ROW_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// lifecycleF5Check: the one Go turn since from wrote its rows by push — one
// pushed first row, and no /turn/row request at all — in go mode; none
// pushed with F5 off.
func lifecycleF5Check(t *testing.T, from int) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	first, http := "row first pushed by Go", "POST /__alma_go/turn/row"
	if lifecycleF5InGo() && lifecycleLocalRowInGo() {
		// G7d step 2: Go writes the first row itself; nothing is pushed.
		eventually(t, 10*time.Second, "assistant row written in Go", func() bool {
			return b27Count(t, from, "[turn-row] thread ", ": assistant row ", " written in Go") == 1
		})
		if k := b27Count(t, from, first); k != 0 {
			t.Errorf("%d row first push(es) with the row written in Go", k)
		}
		if k := b27Count(t, from, http); k != 0 {
			t.Errorf("%d /turn/row request(s) with F5 on", k)
		}
	} else if lifecycleF5InGo() {
		eventually(t, 10*time.Second, "row first pushed by Go", func() bool { return b27Count(t, from, first) == 1 })
		if k := b27Count(t, from, http); k != 0 {
			t.Errorf("%d /turn/row request(s) with F5 on", k)
		}
	} else if k := b27Count(t, from, "pushed by Go", "] turn ", ": row "); k != 0 {
		t.Errorf("%d pushed row line(s) with F5 off", k)
	}
}

// lifecycleLocalRowInGo: G7d step 2 writes the turn's assistant row in Go
// (turns.localRowInGo).
func lifecycleLocalRowInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_LOCAL_ROW") != "1"
}

func lifecycleF6InGo() bool {
	return ctServer() == "go" && os.Getenv("ALMA_NODE_GEN_REFS_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1"
}

// lifecycleF6Check: the Go write since from broadcast typ by a pushed refs
// effect in go mode; none pushed with F6 off.
func lifecycleF6Check(t *testing.T, from int, typ string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	needle := "refs effect pushed by Go: " + typ
	// G7 part 6: with the lazy child idle, Go's own hub served it.
	idle := "refs effect served by Go's hub (Node idle): " + typ
	if lifecycleF6InGo() {
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, from, needle)+b27Count(t, from, idle) >= 1 })
	} else if k := b27Count(t, from, "refs effect pushed by Go"); k != 0 {
		t.Errorf("%d pushed refs effect line(s) with F6 off", k)
	}
}

func lifecycleF7InGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_RT_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1"
}

// lifecycleF7Check: Go's threads-rt op since from came as a push in TURNS
// mode; none pushed with F7 off.
func lifecycleF7Check(t *testing.T, from int, op string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	needle := "[GoBridge] threads-rt " + op + " pushed by Go"
	if lifecycleF7InGo() {
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, from, needle) >= 1 })
	} else if k := b27Count(t, from, "threads-rt", "pushed by Go"); k != 0 {
		t.Errorf("%d pushed threads-rt line(s) with F7 off", k)
	}
}

// lifecycleF8InGo: Go pushes the steps of a Go turn's retry (F8; only when
// Go runs the retry, D1).
func lifecycleF8InGo() bool {
	return lifecycleD1InGo() && os.Getenv("ALMA_NODE_GEN_RETRY_PUSH") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// lifecycleF8Check: thread tid's retry steps since from (ops, in order)
// came as pushes and no /turn/retry request was made, with F8 on; none
// pushed with it off.
func lifecycleF8Check(t *testing.T, from int, tid string, ops ...string) {
	t.Helper()
	if !b24HasLog(t) {
		return
	}
	prefix := "[GoTurn] thread " + tid + ": retry "
	if lifecycleF8InGo() {
		eventually(t, 10*time.Second, "retry steps pushed by Go", func() bool {
			return b27Count(t, from, prefix, " pushed by Go") == len(ops)
		})
		for _, op := range ops {
			if k := b27Count(t, from, prefix+op+" pushed by Go"); k < 1 {
				t.Errorf("thread %s: retry %s not pushed by Go", tid, op)
			}
		}
		if k := b27Count(t, from, "POST /__alma_go/turn/retry"); k != 0 {
			t.Errorf("%d /turn/retry request(s) with F8 on", k)
		}
	} else if k := b27Count(t, from, prefix, " pushed by Go"); k != 0 {
		t.Errorf("thread %s: %d pushed retry line(s) with F8 off", tid, k)
	}
}
