//go:build contract

package contract

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// fanoutIdle polls run-status until the thread reads idle twice in a row
// (what `alma thread wait` does) and returns the last answer.
func fanoutIdle(t *testing.T, c *ctClient, tid string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	idle := 0
	for time.Now().Before(deadline) {
		v := c.get("/api/threads/" + esc(tid) + "/run-status?reply=1").Want(200).Obj()
		if v["busy"] == true {
			idle = 0
		} else if idle++; idle >= 2 {
			return v
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("thread %s never went idle", tid)
	return nil
}

// TestCtThreadFanout: `alma thread send` starts a turn in another thread and
// answers before it runs; run-status reads busy until the turn ends, then the
// turn's ending and its final reply; an upstream failure reads as error.
func TestCtThreadFanout(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	coord := ctThread(t, c, map[string]any{"model": model, "title": "ct fanout coordinator"})
	a := str(ctThread(t, c, map[string]any{"model": model})["id"])
	b := str(ctThread(t, c, map[string]any{"model": model})["id"])
	llm.On(mockllm.MatchUserText("ct-fanout-a"), mockllm.Reply{Text: "ct report A: all green", Delay: 40 * time.Millisecond})
	llm.On(mockllm.MatchUserText("ct-fanout-b"), mockllm.Reply{Status: 400, ErrorMessage: "ct fanout refused"})
	llm.SetDefault(mockllm.Reply{Text: "ct title"})

	// route: POST /api/threads/:threadId/send
	c.post("/api/threads/"+esc(a)+"/send", map[string]any{"text": " "}).Want(400)
	c.post("/api/threads/ct-no-such-thread/send", map[string]any{"text": "x"}).Want(404)
	c.post("/api/threads/"+esc(a)+"/send", map[string]any{"text": "x", "fromThreadId": a}).Want(400)
	// route: GET /api/threads/:threadId/run-status
	c.get("/api/threads/ct-no-such-thread/run-status").Want(404)

	v := c.post("/api/threads/"+esc(a)+"/send", map[string]any{"text": "ct-fanout-a do the thing", "fromThreadId": str(coord["id"])}).Want(202).Obj()
	assertShape(t, "send started", v, obj{"ok": true, "started": true, "threadId": a, "model": "string"})
	// Busy from the accept on, before the turn has registered.
	st := c.get("/api/threads/" + esc(a) + "/run-status").Want(200).Obj()
	assertShape(t, "busy right after send", st, obj{"busy": true, "state": "running"})
	c.post("/api/threads/"+esc(b)+"/send", map[string]any{"text": "ct-fanout-b fail please"}).Want(202)

	st = fanoutIdle(t, c, a)
	assertShape(t, "a done", st, obj{"id": a, "busy": false, "state": "done", "reply": obj{"text": "ct report A: all green", "messageId": "string"}})
	st = fanoutIdle(t, c, b)
	assertShape(t, "b error", st, obj{"id": b, "busy": false, "state": "error"})
	if !strings.Contains(str(st["error"]), "ct fanout refused") {
		t.Fatalf("b's error lacks the upstream message: %v", st["error"])
	}

	// The coordinator's note reached the target turn's request.
	noted := false
	for _, r := range llm.Requests() {
		if mockllm.MatchUserText("ct-fanout-a")(&r) && bytes.Contains(r.Body, []byte("sent by another Alma thread")) {
			noted = true
		}
	}
	if !noted {
		t.Fatalf("thread-send turn's request lacks the coordinator note")
	}

	// The CLI against the same server: wait joins both and exits 1 (b failed).
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not on PATH; CLI half skipped")
	}
	cli, _ := filepath.Abs(filepath.Join("..", "..", "bin", "alma"))
	cmd := exec.Command(node, cli, "thread", "wait", a, b, "--timeout", "60s", "--interval", "500ms")
	cmd.Env = append(os.Environ(), "ALMA_API_URL="+ctBase, "ALMA_THREAD_ID=")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("alma thread wait: %v", err)
	}
	out := stdout.String()
	if code != 1 || !strings.Contains(out, "— done") || !strings.Contains(out, "ct report A: all green") || !strings.Contains(out, "— error") {
		t.Fatalf("alma thread wait exit %d\nstdout:\n%s\nstderr:\n%s", code, out, stderr.String())
	}
	// Waiting on your own thread is refused before any request.
	self := exec.Command(node, cli, "thread", "wait", a)
	self.Env = append(os.Environ(), "ALMA_API_URL="+ctBase, "ALMA_THREAD_ID="+a)
	if outb, err := self.CombinedOutput(); err == nil || !strings.Contains(string(outb), "cannot wait itself") {
		t.Fatalf("self-wait not refused: %v %s", err, outb)
	}
}
