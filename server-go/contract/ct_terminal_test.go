//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"
)

var terminalSessionShape = obj{
	"id": "string", "workspaceId": "string", "threadId": "string|null", "name": "string",
	"createdAt": "string", "cols": "number", "rows": "number", "busy?": "bool", "process?": "string",
}

// ctTermWorkspace creates a workspace over a fresh temp dir and removes
// both when the test ends.
func ctTermWorkspace(t *testing.T, c *ctClient) map[string]any {
	t.Helper()
	dir, err := os.MkdirTemp("", "ct-term-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ws := c.post("/api/workspaces", map[string]any{"path": dir, "name": uniq("ct term")}).Want(201).Obj()
	id := str(ws["id"])
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(id)) })
	return ws
}

// ctTerminal opens a terminal session and kills it when the test ends.
func ctTerminal(t *testing.T, c *ctClient, body map[string]any) map[string]any {
	t.Helper()
	r := c.post("/api/terminal/create", body).Want(200).Obj()
	id := str(r["sessionId"])
	t.Cleanup(func() { c.del("/api/terminal/" + esc(id)) })
	return r
}

// termText joins the terminal_output data received since mark.
func termText(ws *ctWS, mark int) string {
	var b strings.Builder
	for _, m := range ws.since(mark) {
		if m["type"] == "terminal_output" {
			b.WriteString(str(m["data"]))
		}
	}
	return b.String()
}

func TestCtTerminalSessionAndSocket(t *testing.T) {
	c := newClient(t)
	w := ctTermWorkspace(t, c)
	wid := str(w["id"])
	th := ctThread(t, c, nil)
	tid := str(th["id"])
	threads := wsDial(t, "/ws/threads")
	tm := threads.mark()

	// route: POST /api/terminal/create
	created := ctTerminal(t, c, map[string]any{"workspaceId": wid, "threadId": tid, "name": "ct shell"})
	assertShape(t, "POST /api/terminal/create", created, obj{
		"sessionId": "string", "workspaceId": wid, "threadId": tid, "surface": "dock Terminal tab (Artifact Sidebar)",
	})
	sid := str(created["sessionId"])
	// route: WS /ws/threads
	ev := threads.waitFor(tm, 5*time.Second, "terminal_created", isType("terminal_created"))
	assertShape(t, "terminal_created", ev["data"], obj{"threadId": tid, "workspaceId": wid, "sessionId": sid, "name": "ct shell", "remote": false})

	// route: GET /api/terminal/sessions
	for _, q := range []string{"", "?workspaceId=" + esc(wid), "?threadId=" + esc(tid)} {
		ss := c.get("/api/terminal/sessions" + q).Want(200).Obj()
		assertShape(t, "GET /api/terminal/sessions"+q, ss, obj{"sessions": arr{terminalSessionShape}})
		var mine map[string]any
		for _, s := range ss["sessions"].([]any) {
			if dig(s, "id") == sid {
				mine = s.(map[string]any)
			}
		}
		if mine == nil {
			t.Fatalf("sessions%s lacks %s", q, sid)
		}
		assertShape(t, "session", mine, obj{"workspaceId": wid, "threadId": tid, "name": "ct shell", "cols": 80.0, "rows": 24.0})
	}
	if n := len(c.get("/api/terminal/sessions?workspaceId=" + uniq("nows")).Want(200).Obj()["sessions"].([]any)); n != 0 {
		t.Fatalf("sessions of an unknown workspace: %d", n)
	}

	// route: WS /ws/terminal/:rest
	// The socket opens with the grid, then any scrollback.
	ws := wsDial(t, "/ws/terminal/"+sid)
	first := ws.waitFor(0, 5*time.Second, "first frame", func(m map[string]any) bool { return true })
	assertShape(t, "first frame", first, obj{"type": "terminal_resize", "cols": 80.0, "rows": 24.0})

	// Input over the socket reaches the shell; its output comes back.
	marker := uniq("ctterm")
	m := ws.mark()
	ws.send(map[string]any{"type": "input", "data": "echo " + marker + "-$((6*7))\n"})
	eventually(t, 15*time.Second, "echo output over the socket", func() bool {
		return strings.Contains(termText(ws, m), marker+"-42")
	})

	// A resize applies to the PTY and is echoed back to the client.
	m = ws.mark()
	ws.send(map[string]any{"type": "resize", "cols": 100, "rows": 30})
	assertShape(t, "resize", ws.waitFor(m, 5*time.Second, "terminal_resize", isType("terminal_resize")),
		obj{"type": "terminal_resize", "cols": 100.0, "rows": 30.0})

	// route: POST /api/terminal/:id/input
	marker2 := uniq("ctinput")
	m = ws.mark()
	assertShape(t, "POST input", c.post("/api/terminal/"+esc(sid)+"/input", map[string]any{"data": "echo " + marker2 + "-$((2+3))\n"}).Want(200).Obj(), obj{"success": true})
	eventually(t, 15*time.Second, "HTTP input echoed to the socket", func() bool {
		return strings.Contains(termText(ws, m), marker2+"-5")
	})

	// route: GET /api/terminal/:id/output
	out := c.get("/api/terminal/" + esc(sid) + "/output").Want(200).Obj()
	assertShape(t, "GET output", out, obj{"sessionId": sid, "output": "string"})
	if !strings.Contains(str(out["output"]), marker+"-42") || !strings.Contains(str(out["output"]), marker2+"-5") {
		t.Fatalf("output lacks the echoes: %q", out["output"])
	}
	if strings.Contains(str(out["output"]), "\x1b") {
		t.Fatalf("plain output keeps escape sequences")
	}
	raw := c.get("/api/terminal/" + esc(sid) + "/output?raw=1").Want(200).Obj()
	if !strings.Contains(str(raw["output"]), marker+"-42") {
		t.Fatalf("raw output: %q", raw["output"])
	}

	// A second client gets the scrollback replayed after the grid.
	ws2 := wsDial(t, "/ws/terminal/"+sid)
	ws2.waitFor(0, 5*time.Second, "terminal_resize", isType("terminal_resize"))
	eventually(t, 5*time.Second, "scrollback replay", func() bool { return strings.Contains(termText(ws2, 0), marker+"-42") })

	// route: DELETE /api/terminal/:id
	tm = threads.mark()
	m = ws.mark()
	assertShape(t, "DELETE", c.del("/api/terminal/"+esc(sid)).Want(200).Obj(), obj{"success": true})
	ws.waitFor(m, 5*time.Second, "terminal_killed", isType("terminal_killed"))
	assertShape(t, "terminal_closed", threads.waitFor(tm, 5*time.Second, "terminal_closed", isType("terminal_closed"))["data"],
		obj{"threadId": tid, "workspaceId": wid, "sessionId": sid})
	if ex, ok := ws.tryWaitFor(m, 500*time.Millisecond, isType("terminal_exit")); ok {
		t.Fatalf("a killed session also sent %v", ex)
	}
	c.del("/api/terminal/" + esc(sid)).Want(404)
	c.get("/api/terminal/" + esc(sid) + "/output").Want(404)

	// The socket of a session that is gone answers with an error frame.
	gone := wsDial(t, "/ws/terminal/"+sid)
	assertShape(t, "unknown session frame", gone.waitFor(0, 5*time.Second, "error", isType("error")),
		obj{"type": "error", "error": "Terminal session not found"})
}

func TestCtTerminalShellExit(t *testing.T) {
	c := newClient(t)
	w := ctTermWorkspace(t, c)
	th := ctThread(t, c, nil)
	threads := wsDial(t, "/ws/threads")
	sid := str(ctTerminal(t, c, map[string]any{"workspaceId": w["id"], "threadId": th["id"]})["sessionId"])
	ws := wsDial(t, "/ws/terminal/"+sid)
	ws.waitFor(0, 5*time.Second, "terminal_resize", isType("terminal_resize"))
	tm := threads.mark()
	// route: WS /ws/terminal/:rest
	ws.send(map[string]any{"type": "input", "data": "exit 3\n"})
	assertShape(t, "terminal_exit", ws.waitFor(0, 15*time.Second, "terminal_exit", isType("terminal_exit")), obj{"type": "terminal_exit", "exitCode": 3.0})
	// route: WS /ws/threads
	threads.waitFor(tm, 5*time.Second, "terminal_closed", isType("terminal_closed"))
	// route: GET /api/terminal/sessions
	for _, s := range c.get("/api/terminal/sessions").Want(200).Obj()["sessions"].([]any) {
		if dig(s, "id") == sid {
			t.Fatalf("exited session still listed")
		}
	}
	// route: DELETE /api/terminal/:id
	c.del("/api/terminal/" + esc(sid)).Want(404)
}

func TestCtTerminalExec(t *testing.T) {
	c := newClient(t)
	w := ctTermWorkspace(t, c)
	wid := str(w["id"])

	// route: POST /api/terminal/exec
	r := c.post("/api/terminal/exec", map[string]any{"command": "echo ct-exec-$((3*4)); false", "workspaceId": wid, "timeout": 20000}).Want(200).Obj()
	assertShape(t, "POST /api/terminal/exec", r, obj{"sessionId": "string", "output": "string", "exitCode": 1.0, "timedOut": false})
	sid := str(r["sessionId"])
	t.Cleanup(func() { c.del("/api/terminal/" + esc(sid)) })
	if !strings.Contains(str(r["output"]), "ct-exec-12") || strings.Contains(str(r["output"]), "__ALMA_") {
		t.Fatalf("exec output: %q", r["output"])
	}
	// The workspace's agent session is reused, and named "agent".
	r2 := c.post("/api/terminal/exec", map[string]any{"command": "echo again", "workspaceId": wid, "timeout": 20000}).Want(200).Obj()
	if r2["sessionId"] != sid || r2["exitCode"] != 0.0 || !strings.Contains(str(r2["output"]), "again") {
		t.Fatalf("second exec: %v", r2)
	}
	ss := c.get("/api/terminal/sessions?workspaceId=" + esc(wid)).Want(200).Obj()["sessions"].([]any)
	if len(ss) != 1 || dig(ss, 0, "name") != "agent" || dig(ss, 0, "threadId") != nil {
		t.Fatalf("agent sessions: %v", ss)
	}
	// An explicit sessionId targets that session.
	if c.post("/api/terminal/exec", map[string]any{"command": "true", "sessionId": sid, "timeout": 20000}).Want(200).Obj()["sessionId"] != sid {
		t.Fatalf("exec by sessionId")
	}
	// The exec markers are filtered from the plain output read.
	if out := str(c.get("/api/terminal/" + esc(sid) + "/output").Want(200).Obj()["output"]); strings.Contains(out, "__ALMA_") {
		t.Fatalf("output keeps exec markers: %q", out)
	}
	// A timeout returns what was captured so far.
	to := c.post("/api/terminal/exec", map[string]any{"command": "sleep 3", "sessionId": sid, "timeout": 300}).Want(200).Obj()
	assertShape(t, "timed out", to, obj{"sessionId": sid, "output": "string", "exitCode": "null", "timedOut": true})

	// A thread with a workspace resolves to a session in it.
	th := ctThread(t, c, map[string]any{"workspaceId": wid})
	r3 := c.post("/api/terminal/exec", map[string]any{"command": "echo via-thread", "threadId": th["id"], "timeout": 20000}).Want(200).Obj()
	t.Cleanup(func() { c.del("/api/terminal/" + esc(str(r3["sessionId"]))) })
	if !strings.Contains(str(r3["output"]), "via-thread") {
		t.Fatalf("exec via thread: %v", r3)
	}
}

func TestCtTerminalValidation(t *testing.T) {
	c := newClient(t)
	missing := uniq("nope")
	// route: POST /api/terminal/create
	if c.post("/api/terminal/create", map[string]any{}).Want(400).Obj()["error"] != "workspaceId is required" {
		t.Fatalf("create without workspaceId")
	}
	if c.post("/api/terminal/create", map[string]any{"workspaceId": missing}).Want(404).Obj()["error"] != "Workspace not found" {
		t.Fatalf("create in unknown workspace")
	}
	// route: POST /api/terminal/exec
	for _, body := range []map[string]any{{}, {"command": "  "}, {"command": 5}} {
		if c.post("/api/terminal/exec", body).Want(400).Obj()["error"] != "command (string) is required" {
			t.Fatalf("exec %v", body)
		}
	}
	if c.post("/api/terminal/exec", map[string]any{"command": "true", "sessionId": missing}).Want(404).Obj()["error"] != "Terminal session "+missing+" not found" {
		t.Fatalf("exec unknown session")
	}
	noTarget := "Provide sessionId, workspaceId, or a threadId whose thread has a workspace"
	if c.post("/api/terminal/exec", map[string]any{"command": "true"}).Want(400).Obj()["error"] != noTarget {
		t.Fatalf("exec without a target")
	}
	if c.post("/api/terminal/exec", map[string]any{"command": "true", "threadId": missing}).Want(400).Obj()["error"] != noTarget {
		t.Fatalf("exec unknown thread")
	}
	if c.post("/api/terminal/exec", map[string]any{"command": "true", "workspaceId": missing}).Want(404).Obj()["error"] != "Workspace "+missing+" not found" {
		t.Fatalf("exec unknown workspace")
	}
	// route: POST /api/terminal/:id/input
	if c.post("/api/terminal/"+missing+"/input", map[string]any{"data": "x"}).Want(404).Obj()["error"] != "Terminal session not found" {
		t.Fatalf("input unknown session")
	}
	if c.post("/api/terminal/"+missing+"/input", map[string]any{"data": 1}).Want(400).Obj()["error"] != "data (string) is required" {
		t.Fatalf("input without data")
	}
	// route: GET /api/terminal/:id/output
	if c.get("/api/terminal/"+missing+"/output").Want(404).Obj()["error"] != "Terminal session not found" {
		t.Fatalf("output unknown session")
	}
	// route: DELETE /api/terminal/:id
	if c.del("/api/terminal/"+missing).Want(404).Obj()["error"] != "Terminal session not found" {
		t.Fatalf("delete unknown session")
	}
	// route: WS /ws/terminal/:rest
	ws := wsDial(t, "/ws/terminal/"+missing)
	assertShape(t, "unknown session", ws.waitFor(0, 5*time.Second, "error", isType("error")), obj{"type": "error", "error": "Terminal session not found"})
}
