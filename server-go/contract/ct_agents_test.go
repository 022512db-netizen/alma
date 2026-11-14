//go:build contract

package contract

import "testing"

// /api/agents lists the CLI coding agents found on PATH (which + --version;
// nothing is started) and Alma's own subagent tasks.

func TestCtAgents(t *testing.T) {
	c := newClient(t)

	// route: GET /api/agents
	a := c.get("/api/agents").Want(200).Obj()
	assertShape(t, "agents", a, obj{
		"discovered": "array", "running": "array", "recent": "array",
		"stats": obj{"totalDiscovered": "number", "totalRunning": "number", "totalCompleted": "number", "totalFailed": "number"},
	})
	names := map[string]bool{}
	installed := 0
	for _, d := range a["discovered"].([]any) {
		assertShape(t, "discovered[]", d, obj{"name": "string", "bin": "string", "type": "string", "icon": "string",
			"installed": "bool", "path": "string|null", "version": "string|null"})
		names[str(dig(d, "bin"))] = true
		if dig(d, "installed") == true {
			installed++
			if dig(d, "path") == nil {
				t.Fatalf("installed agent without a path: %v", d)
			}
		} else if dig(d, "path") != nil || dig(d, "version") != nil {
			t.Fatalf("missing agent with a path: %v", d)
		}
	}
	for _, b := range []string{"acpx", "claude", "codex", "opencode", "pi"} {
		if !names[b] {
			t.Fatalf("discovered lacks %s: %v", b, a["discovered"])
		}
	}
	if dig(a, "stats", "totalDiscovered") != float64(installed) || dig(a, "stats", "totalRunning") != float64(len(a["running"].([]any))) {
		t.Fatalf("stats disagree with the lists: %v", a["stats"])
	}
	for _, r := range a["running"].([]any) {
		assertShape(t, "running[]", r, obj{"id": "string", "description": "any", "type": "any", "model": "any", "status": "string",
			"createdAt": "string", "updatedAt": "string", "runMinutes": "number"})
	}
	for _, r := range a["recent"].([]any) {
		assertShape(t, "recent[]", r, obj{"id": "string", "status": "string", "createdAt": "string"})
		if s := dig(r, "status"); s != "completed" && s != "failed" {
			t.Fatalf("recent task with status %v", s)
		}
	}

	// route: GET /api/agents/tasks/:taskId
	wantErr(t, c.get("/api/agents/tasks/ct-no-such-task"), 404, "Task not found")
	// route: POST /api/agents/tasks/:taskId/resume
	wantErr(t, c.post("/api/agents/tasks/ct-no-such-task/resume", nil), 404, "Task not found")

	// A listed task has a detail view.
	var tasks []any
	tasks = append(tasks, a["running"].([]any)...)
	tasks = append(tasks, a["recent"].([]any)...)
	if len(tasks) > 0 {
		id := str(dig(tasks[0], "id"))
		d := c.get("/api/agents/tasks/" + esc(id)).Want(200).Obj()
		assertShape(t, "task detail", d, obj{"task": obj{"id": id, "status": "string", "createdAt": "string", "updatedAt": "string"}, "messages": "array"})
		for _, m := range d["messages"].([]any) {
			assertShape(t, "messages[]", m, obj{"role": "string", "content": "string"})
		}
		if dig(tasks[0], "status") == "running" || dig(tasks[0], "status") == "created" || dig(tasks[0], "status") == "resumed" {
			wantErr(t, c.post("/api/agents/tasks/"+esc(id)+"/resume", nil), 409, "Task is already running")
		}
	}
}
