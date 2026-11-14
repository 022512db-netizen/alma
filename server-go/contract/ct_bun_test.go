//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"
)

var bunSessionShape = obj{
	"id": "string", "status": "string", "startTime": "number", "endTime?": "number",
	"result?": obj{"success": "bool", "stdout": "string", "stderr": "string", "exitCode": "number|null", "duration": "number", "error?": "string"},
}

func TestCtBunStatus(t *testing.T) {
	c := newClient(t)
	// route: GET /api/bun/status
	st := c.get("/api/bun/status").Want(200).Obj()
	assertShape(t, "GET /api/bun/status", st, obj{"installed": "bool", "path?": "string"})
	if (st["installed"] == true) != (str(st["path"]) != "") {
		t.Fatalf("installed and path disagree: %v", st)
	}
	// route: POST /api/bun/install
	// Bun ships with the app: install is a no-op that always succeeds.
	assertShape(t, "POST /api/bun/install", c.post("/api/bun/install", map[string]any{}).Want(200).Obj(),
		obj{"success": true, "message": "Bun is bundled with the application"})
}

func TestCtBunExecuteValidation(t *testing.T) {
	c := newClient(t)
	// route: POST /api/bun/execute
	for _, body := range []any{map[string]any{}, map[string]any{"code": ""}, map[string]any{"code": 42}} {
		if c.post("/api/bun/execute", body).Want(400).Obj()["error"] != "Code is required" {
			t.Fatalf("execute %v", body)
		}
	}
	missing := uniq("bun-nope")
	// route: GET /api/bun/executions/:id
	if c.get("/api/bun/executions/"+missing).Want(404).Obj()["error"] != "Execution not found" {
		t.Fatalf("GET unknown execution")
	}
	// route: DELETE /api/bun/executions/:id
	if c.del("/api/bun/executions/"+missing).Want(404).Obj()["error"] != "Execution not found or already completed" {
		t.Fatalf("DELETE unknown execution")
	}
	// route: WS /ws/bun/:rest
	// An unknown execution: the socket opens and stays silent.
	ws := wsDial(t, "/ws/bun/"+missing)
	time.Sleep(500 * time.Millisecond)
	if got := ws.since(0); len(got) != 0 {
		t.Fatalf("/ws/bun for an unknown execution sent %v", got)
	}
}

func TestCtBunExecute(t *testing.T) {
	c := newClient(t)
	installed := c.get("/api/bun/status").Want(200).Obj()["installed"] == true
	// route: POST /api/bun/execute
	r := c.post("/api/bun/execute", map[string]any{"code": "console.log('ct-bun-' + (6*7))", "language": "javascript"})
	if !installed {
		// No bundled bun (the plain-Node harness has neither resources/bun
		// nor vendor/bun): execute is a 500 naming the missing runtime.
		if r.Want(500).Obj()["error"] != "Bun runtime not found" {
			t.Fatalf("execute without bun: %s", r.Body)
		}
		return
	}
	id := str(r.Want(200).Obj()["executionId"])
	if id == "" {
		t.Fatalf("execute: %s", r.Body)
	}
	// route: GET /api/bun/executions/:id
	var s map[string]any
	eventually(t, 30*time.Second, "bun execution to finish", func() bool {
		s = c.get("/api/bun/executions/" + esc(id)).Want(200).Obj()
		return s["result"] != nil
	})
	assertShape(t, "GET /api/bun/executions/:id", s, bunSessionShape)
	if !strings.Contains(str(dig(s, "result", "stdout")), "ct-bun-42") || dig(s, "result", "success") != true {
		t.Fatalf("execution result: %v", s["result"])
	}
	// route: WS /ws/bun/:rest
	// A finished execution: the socket replays the exit at once.
	ws := wsDial(t, "/ws/bun/"+id)
	ws.waitFor(0, 5*time.Second, "exit", isType("exit"))
	// route: DELETE /api/bun/executions/:id
	c.del("/api/bun/executions/" + esc(id)).Want(404)

	// A long run can be cancelled.
	id = str(c.post("/api/bun/execute", map[string]any{"code": "await new Promise(r => setTimeout(r, 60000))"}).Want(200).Obj()["executionId"])
	assertShape(t, "DELETE /api/bun/executions/:id", c.del("/api/bun/executions/"+esc(id)).Want(200).Obj(), obj{"cancelled": true})
}
