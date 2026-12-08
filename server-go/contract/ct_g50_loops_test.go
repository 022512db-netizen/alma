//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// GET /api/loops (server.ts listLoopsApi): every running loop, for the
// phone's Routines list. Node's, and Go's while Node is idle (G50,
// server/g50_loops.go), answer alike.
func TestCtLoopsList(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, map[string]any{"title": "ct-g50 list"})["id"])
	t.Cleanup(func() { c.del("/api/threads/" + esc(tid) + "/loop") })
	find := func() map[string]any {
		t.Helper()
		// route: GET /api/loops
		o := c.get("/api/loops").Want(200).Obj()
		ls, ok := o["loops"].([]any)
		if !ok || len(o) != 1 {
			t.Fatalf("loops: %v", o)
		}
		for _, l := range ls {
			if m, _ := l.(map[string]any); m != nil && m["threadId"] == tid {
				return m
			}
		}
		return nil
	}
	if find() != nil {
		t.Fatal("listed before a loop")
	}
	set := c.put("/api/threads/"+esc(tid)+"/loop", map[string]any{"prompt": "ct-g50 poll every 5 minutes"}).Want(200).Obj()
	l := find()
	if l == nil {
		t.Fatal("not listed")
	}
	started, _ := dig(set, "loop", "startedAt").(float64)
	want := []string{"threadId", "title", "prompt", "intervalMs", "startedAt", "iterations", "nextAt"}
	if len(l) != len(want) || l["title"] != "ct-g50 list" || l["prompt"] != "ct-g50 poll" || l["intervalMs"] != float64(300000) ||
		l["startedAt"] != started || l["iterations"] != float64(0) || l["nextAt"] != started+300000 {
		t.Fatalf("listed: %v (set %v)", l, set)
	}
	c.del("/api/threads/" + esc(tid) + "/loop").Want(200)
	if find() != nil {
		t.Fatal("listed after a stop")
	}
}

// G50, a loop while Node is idle: on a fresh lazy server a loop set and
// then made due fires from Go's 20 s timer as a loop turn the idle driver
// runs, and Node never starts. Run alone, on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG50IdleLoop$' sh server-go/scripts/contract.sh go
func TestCtG50IdleLoop(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || os.Getenv("ALMA_NODE_GO_STARTED_TURN") == "1" ||
		os.Getenv("ALMA_NODE_GEN_LAZY_LOOPS") == "1" || os.Getenv("ALMA_NODE_LOOPS") == "1" || os.Getenv("ALMA_NODE_GEN_LAZY_THREADSRT") == "1" || logPath == "" {
		t.Skip("idle loop: go mode, fresh lazy server, Go's turns on")
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	t.Cleanup(func() { c.del("/api/threads/" + esc(tid) + "/loop") })
	logCount := func(s string) int {
		b, _ := os.ReadFile(logPath)
		return strings.Count(string(b), s)
	}
	llm.On(tfStream("ct-g50 poll"), mockllm.Reply{Text: "ct-g50 polled"})

	// Set (Go's timer takes the thread), then made due: started two
	// minutes ago, so the next tick fires it.
	c.put("/api/threads/"+esc(tid)+"/loop", map[string]any{"prompt": "ct-g50 poll"}).Want(200)
	ago := float64(time.Now().Add(-2 * time.Minute).UnixMilli())
	c.put("/api/threads/"+esc(tid), map[string]any{"metadata": map[string]any{"loop": map[string]any{
		"prompt": "ct-g50 poll", "intervalMs": 60000, "startedAt": ago, "iterations": 0}}}).Want(200)
	eventually(t, 45*time.Second, "loop turn answered", func() bool {
		if b24Generating(t, c, tid) {
			return false
		}
		ids, rows := tfRows(t, c, tid)
		return len(ids) == 2 && assistantText(rows[ids[1]]) == "ct-g50 polled"
	})
	tfIdle(t, c, tid)
	g21NoNode(t, logPath, "loop")

	ids, rows := tfRows(t, c, tid)
	if md := dig(rows[ids[0]], "metadata"); dig(md, "almaLoopTurn") != true {
		t.Fatalf("sent row metadata %v", md)
	}
	lo := c.get("/api/threads/" + esc(tid) + "/loop").Want(200).Obj()
	if lo["active"] != true || dig(lo, "loop", "iterations") != float64(1) || dig(lo, "loop", "lastFiredAt") == nil {
		t.Fatalf("loop after the fire: %v", lo)
	}
	if n := logCount("[Loop] thread " + tid + ": turn started from Go"); n != 1 {
		t.Fatalf("%d loop turns started from Go, want 1", n)
	}
	if n := logCount("Node prepares it"); n != 0 {
		t.Fatalf("%d sends went to Node", n)
	}
	c.del("/api/threads/" + esc(tid) + "/loop").Want(200)
	g21NoNode(t, logPath, "loop stop")
}
