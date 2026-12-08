//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// The scheduled-send routes (server.ts getScheduledSendApi /
// setScheduledSendApi / clearScheduledSendApi): Node's, and Go's while
// Node is idle (G49, server/g49_schedsend.go) answer alike.
func TestCtScheduledSendRoutes(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, map[string]any{"title": "ct-g49 routes"})["id"])
	path := "/api/threads/" + esc(tid) + "/scheduled-send"

	// route: GET /api/threads/:id/scheduled-send
	if o := c.get(path).Want(200).Obj(); len(o) != 1 || o["scheduledSend"] != nil {
		t.Fatalf("none: %v", o)
	}
	// route: PUT /api/threads/:id/scheduled-send
	if e := c.put("/api/threads/ct-g49-none/scheduled-send", map[string]any{"text": "x", "at": 1}).Want(404).Obj(); e["error"] != "thread not found" {
		t.Fatalf("missing thread: %v", e)
	}
	for _, bad := range []struct {
		body map[string]any
		err  string
	}{
		{map[string]any{"text": " ", "at": 1}, "text is required"},
		{map[string]any{"text": strings.Repeat("y", 4001), "at": 1}, "text is longer than 4000 characters"},
		{map[string]any{"text": "x"}, "at must be a time (ms epoch or ISO 8601)"},
		{map[string]any{"text": "x", "at": -5}, "at must be a time (ms epoch or ISO 8601)"},
		{map[string]any{"text": "x", "at": time.Now().Add(31 * 24 * time.Hour).UnixMilli()}, "at is more than 30 days ahead"},
	} {
		if e := c.put(path, bad.body).Want(400).Obj(); e["error"] != bad.err {
			t.Fatalf("%v: %v", bad.body, e)
		}
	}
	at := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Millisecond)
	o := c.put(path, map[string]any{"text": " ct-g49 later ", "at": at.Format("2006-01-02T15:04:05.000Z")}).Want(200).Obj()
	if dig(o, "scheduledSend", "text") != "ct-g49 later" || dig(o, "scheduledSend", "at") != float64(at.UnixMilli()) {
		t.Fatalf("set: %v", o)
	}
	if g := c.get(path).Want(200).Obj(); dig(g, "scheduledSend", "at") != float64(at.UnixMilli()) || dig(g, "scheduledSend", "createdAt") != dig(o, "scheduledSend", "createdAt") {
		t.Fatalf("get: %v", g)
	}
	th := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	if dig(th, "metadata", "scheduledSend", "text") != "ct-g49 later" {
		t.Fatalf("thread metadata: %v", dig(th, "metadata"))
	}
	// route: DELETE /api/threads/:id/scheduled-send
	if d := c.del(path).Want(200).Obj(); len(d) != 1 || d["cancelled"] != "ct-g49 later" {
		t.Fatalf("cancel: %v", d)
	}
	if d := c.del(path).Want(200).Obj(); len(d) != 1 || d["cancelled"] != nil {
		t.Fatalf("cancel none: %v", d)
	}
	if o := c.get(path).Want(200).Obj(); o["scheduledSend"] != nil {
		t.Fatalf("after cancel: %v", o)
	}
}

// G49, a scheduled send while Node is idle: on a fresh lazy server a send
// set for now goes out from Go's timer as a scheduled-send turn the idle
// driver runs, and Node never starts. Run alone, on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG49IdleScheduledSend$' sh server-go/scripts/contract.sh go
func TestCtG49IdleScheduledSend(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || os.Getenv("ALMA_NODE_GO_STARTED_TURN") == "1" ||
		os.Getenv("ALMA_NODE_GEN_LAZY_SCHEDULEDSEND") == "1" || os.Getenv("ALMA_NODE_SCHEDULEDSEND") == "1" || logPath == "" {
		t.Skip("idle scheduled send: go mode, fresh lazy server, Go's turns on")
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	logCount := func(s string) int {
		b, _ := os.ReadFile(logPath)
		return strings.Count(string(b), s)
	}
	llm.On(tfStream("ct-g49 go on"), mockllm.Reply{Text: "ct-g49 went on"})

	// Due now: the PUT pokes Go's timer.
	c.put("/api/threads/"+esc(tid)+"/scheduled-send", map[string]any{"text": "ct-g49 go on", "at": 1}).Want(200)
	eventually(t, 30*time.Second, "scheduled turn answered", func() bool {
		if b24Generating(t, c, tid) {
			return false
		}
		ids, rows := tfRows(t, c, tid)
		return len(ids) == 2 && assistantText(rows[ids[1]]) == "ct-g49 went on"
	})
	tfIdle(t, c, tid)
	g21NoNode(t, logPath, "scheduled send")

	ids, rows := tfRows(t, c, tid)
	if md := dig(rows[ids[0]], "metadata"); dig(md, "almaScheduledSend") != true {
		t.Fatalf("sent row metadata %v", md)
	}
	if o := c.get("/api/threads/" + esc(tid) + "/scheduled-send").Want(200).Obj(); o["scheduledSend"] != nil {
		t.Fatalf("not cleared: %v", o)
	}
	if n := logCount("[ScheduledSend] thread " + tid + ": turn started from Go"); n != 1 {
		t.Fatalf("%d scheduled turns started from Go, want 1", n)
	}
	if n := logCount("Node prepares it"); n != 0 {
		t.Fatalf("%d sends went to Node", n)
	}
}
