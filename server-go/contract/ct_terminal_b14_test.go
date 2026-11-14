//go:build contract

package contract

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// B14: the terminal sessions moved to Go. These pin what the move could
// break: thread deletion's kills and broadcast order, the grid shared by
// several clients, requests Node's body parsers decode (urlencoded: Go
// leaves them to Node, which runs them on Go's sessions), and the
// socket's frames and close codes.

func termSessions(t *testing.T, c *ctClient, q string) []any {
	t.Helper()
	return c.get("/api/terminal/sessions" + q).Want(200).Obj()["sessions"].([]any)
}

func termListed(t *testing.T, c *ctClient, sid string) map[string]any {
	t.Helper()
	for _, s := range termSessions(t, c, "") {
		if dig(s, "id") == sid {
			return s.(map[string]any)
		}
	}
	return nil
}

func TestCtTerminalThreadDeleteKills(t *testing.T) {
	c := newClient(t)
	w := ctTermWorkspace(t, c)
	wid := str(w["id"])
	tid := str(ctThread(t, c, nil)["id"])
	threads := wsDial(t, "/ws/threads")
	a := str(ctTerminal(t, c, map[string]any{"workspaceId": wid, "threadId": tid})["sessionId"])
	b := str(ctTerminal(t, c, map[string]any{"workspaceId": wid, "threadId": tid, "name": "second"})["sessionId"])
	other := str(ctTerminal(t, c, map[string]any{"workspaceId": wid})["sessionId"])
	sock := wsDial(t, "/ws/terminal/"+a)
	sock.waitFor(0, 5*time.Second, "terminal_resize", isType("terminal_resize"))

	tm := threads.mark()
	m := sock.mark()
	// route: DELETE /api/threads/:id
	c.del("/api/threads/"+esc(tid)).Want(200, 204)
	sock.waitFor(m, 5*time.Second, "terminal_killed", isType("terminal_killed"))
	threads.waitFor(tm, 5*time.Second, "thread_deleted", isType("thread_deleted"))
	// Both sessions' terminal_closed come before thread_deleted, in creation order.
	var order []string
	for _, e := range threads.since(tm) {
		switch e["type"] {
		case "terminal_closed":
			order = append(order, str(dig(e, "data", "sessionId")))
		case "thread_deleted":
			order = append(order, "deleted")
		}
	}
	if strings.Join(order, ",") != a+","+b+",deleted" {
		t.Fatalf("broadcast order %v, want %s,%s,deleted", order, a, b)
	}
	eventually(t, 5*time.Second, "the thread's sessions to go", func() bool {
		return termListed(t, c, a) == nil && termListed(t, c, b) == nil
	})
	if termListed(t, c, other) == nil {
		t.Fatalf("a session of no thread died with the thread")
	}
	// route: GET /api/terminal/:id/output
	c.get("/api/terminal/" + esc(a) + "/output").Want(404)
}

func TestCtTerminalSharedGrid(t *testing.T) {
	c := newClient(t)
	w := ctTermWorkspace(t, c)
	sid := str(ctTerminal(t, c, map[string]any{"workspaceId": w["id"]})["sessionId"])
	// route: WS /ws/terminal/:rest
	big := wsDial(t, "/ws/terminal/"+sid)
	big.waitFor(0, 5*time.Second, "terminal_resize", isType("terminal_resize"))
	m := big.mark()
	big.send(map[string]any{"type": "resize", "cols": 140, "rows": 45})
	big.waitFor(m, 5*time.Second, "140x45", func(f map[string]any) bool { return f["type"] == "terminal_resize" && f["cols"] == 140.0 })

	small := wsDial(t, "/ws/terminal/"+sid)
	assertShape(t, "second client's grid", small.waitFor(0, 5*time.Second, "terminal_resize", isType("terminal_resize")),
		obj{"type": "terminal_resize", "cols": 140.0, "rows": 45.0})
	m, sm := big.mark(), small.mark()
	small.send(map[string]any{"type": "resize", "cols": 100.7, "rows": "60"})
	// Both run at the smallest: 100 cols (floored), 45 rows.
	for _, s := range []*ctWS{big, small} {
		mk := m
		if s == small {
			mk = sm
		}
		assertShape(t, "shared grid", s.waitFor(mk, 5*time.Second, "100x45", isType("terminal_resize")),
			obj{"type": "terminal_resize", "cols": 100.0, "rows": 45.0})
	}
	// route: GET /api/terminal/sessions
	assertShape(t, "listed grid", termListed(t, c, sid), obj{"cols": 100.0, "rows": 45.0})
	// A grid node-pty would refuse is ignored.
	m = small.mark()
	small.send(map[string]any{"type": "resize", "cols": 1, "rows": 10})
	small.send(map[string]any{"type": "resize", "cols": "x"})
	if f, ok := small.tryWaitFor(m, 400*time.Millisecond, isType("terminal_resize")); ok {
		t.Fatalf("a refused grid answered %v", f)
	}
	// The smaller client leaves: the PTY grows back.
	m = big.mark()
	small.conn.Close(websocket.StatusNormalClosure, "")
	assertShape(t, "grown back", big.waitFor(m, 5*time.Second, "140x45", isType("terminal_resize")),
		obj{"type": "terminal_resize", "cols": 140.0, "rows": 45.0})
	eventually(t, 5*time.Second, "the listed grid to grow back", func() bool { return termListed(t, c, sid)["cols"] == 140.0 })
	// The size the PTY runs at is what the shell sees.
	m = big.mark()
	big.send(map[string]any{"type": "input", "data": "stty size\n"})
	eventually(t, 10*time.Second, "stty size", func() bool { return strings.Contains(termText(big, m), "45 140") })
}

func TestCtTerminalSocketFrames(t *testing.T) {
	c := newClient(t)
	w := ctTermWorkspace(t, c)
	sid := str(ctTerminal(t, c, map[string]any{"workspaceId": w["id"]})["sessionId"])
	// route: WS /ws/terminal/:rest
	ws := wsDial(t, "/ws/terminal/"+sid)
	ws.waitFor(0, 5*time.Second, "terminal_resize", isType("terminal_resize"))
	// Input as a byte array (Buffer.from on the server), garbage that is
	// ignored, and multi-byte text.
	m := ws.mark()
	var bytesIn []int
	for _, b := range []byte("echo bytes-$((8*8))\n") {
		bytesIn = append(bytesIn, int(b))
	}
	ws.send(map[string]any{"type": "input", "data": bytesIn})
	if err := ws.conn.Write(t.Context(), websocket.MessageText, []byte("{not json")); err != nil {
		t.Fatal(err)
	}
	ws.send(map[string]any{"type": "nope"})
	ws.send(map[string]any{"type": "input", "data": "printf '%s\\n' \"中文-$((7*6))\"\n"})
	eventually(t, 10*time.Second, "both echoes", func() bool {
		s := termText(ws, m)
		return strings.Contains(s, "bytes-64") && strings.Contains(s, "中文-42")
	})
	// A reconnecting client gets the grid, then the scrollback in one frame.
	re := wsDial(t, "/ws/terminal/"+sid)
	first := re.waitFor(0, 5*time.Second, "replay", isType("terminal_output"))
	if msgs := re.since(0); len(msgs) < 2 || msgs[0]["type"] != "terminal_resize" {
		t.Fatalf("opening frames %v", msgs)
	}
	if !strings.Contains(str(first["data"]), "中文-42") {
		t.Fatalf("replay %q", first["data"])
	}
	// An unknown session: the error frame, then a close without a status.
	gone := wsDial(t, "/ws/terminal/"+uniq("gone")+"?x=1")
	code, _ := wsaClosed(t, gone, 5*time.Second)
	if code != websocket.StatusNoStatusRcvd {
		t.Fatalf("unknown session closed with %d", code)
	}
	if msgs := gone.since(0); len(msgs) != 1 || msgs[0]["error"] != "Terminal session not found" {
		t.Fatalf("unknown session frames %v", msgs)
	}
}

func TestCtTerminalFormBodiesAndQueries(t *testing.T) {
	c := newClient(t)
	w := ctTermWorkspace(t, c)
	wid := str(w["id"])
	th := ctThread(t, c, nil)
	tid := str(th["id"])
	form := func(path string, v url.Values) *ctResp {
		t.Helper()
		c.hdr.Set("Content-Type", "application/x-www-form-urlencoded")
		defer c.hdr.Del("Content-Type")
		return c.post(path, []byte(v.Encode()))
	}
	threads := wsDial(t, "/ws/threads")
	tm := threads.mark()
	// route: POST /api/terminal/create
	r := form("/api/terminal/create", url.Values{"workspaceId": {wid}, "threadId": {tid}}).Want(200).Obj()
	assertShape(t, "form create", r, obj{"sessionId": "string", "workspaceId": wid, "threadId": tid})
	sid := str(r["sessionId"])
	t.Cleanup(func() { c.del("/api/terminal/" + esc(sid)) })
	assertShape(t, "terminal_created", threads.waitFor(tm, 5*time.Second, "terminal_created", isType("terminal_created"))["data"],
		obj{"sessionId": sid, "name": "null", "remote": false})
	assertShape(t, "unnamed", termListed(t, c, sid), obj{"name": "", "threadId": tid})

	// route: POST /api/terminal/:id/input
	assertShape(t, "form input", form("/api/terminal/"+esc(sid)+"/input", url.Values{"data": {"echo form-$((5*5))\n"}}).Want(200).Obj(), obj{"success": true})
	c.post("/api/terminal/"+esc(sid)+"/input", map[string]any{"data": ""}).Want(200)
	eventually(t, 10*time.Second, "form input output", func() bool {
		return strings.Contains(str(c.get("/api/terminal/" + esc(sid) + "/output").Want(200).Obj()["output"]), "form-25")
	})
	// A form's data[]=x is an array: not a string.
	form("/api/terminal/"+esc(sid)+"/input", url.Values{"data[]": {"x"}}).Want(400)

	// route: POST /api/terminal/exec
	// A form's timeout is a string: the default applies.
	x := form("/api/terminal/exec", url.Values{"command": {"echo form-exec"}, "sessionId": {sid}, "timeout": {"5"}}).Want(200).Obj()
	assertShape(t, "form exec", x, obj{"sessionId": sid, "exitCode": 0.0, "timedOut": false})
	if !strings.Contains(str(x["output"]), "form-exec") {
		t.Fatalf("form exec %v", x)
	}
	if e := c.post("/api/terminal/exec", map[string]any{"command": "true", "sessionId": 5}).Want(404).Obj()["error"]; e != "Terminal session 5 not found" {
		t.Fatalf("numeric sessionId: %v", e)
	}

	// route: GET /api/terminal/sessions
	// A repeated key is an array, which no session's threadId equals.
	if n := len(termSessions(t, c, "?threadId="+esc(tid)+"&threadId="+esc(tid))); n != 0 {
		t.Fatalf("repeated threadId matched %d", n)
	}
	if n := len(termSessions(t, c, "?threadId="+esc(tid)+"&workspaceId="+uniq("x"))); n != 1 {
		t.Fatalf("threadId first: %d", n)
	}
	// route: GET /api/terminal/:id/output
	// raw is only "1".
	if out := str(c.get("/api/terminal/" + esc(sid) + "/output?raw=true").Want(200).Obj()["output"]); strings.Contains(out, "\x1b") {
		t.Fatalf("raw=true kept escapes")
	}
}
