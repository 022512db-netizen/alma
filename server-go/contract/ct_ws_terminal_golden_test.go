//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The integrated terminal (/api/terminal/* and WS /ws/terminal/:rest)
// recorded as one transcript in node mode (CT_UPDATE_GOLDEN=1, node-pty);
// go mode (Go's creack/pty manager), go-proxy and ALMA_NODE_WS_TERMINAL=1
// must match it byte for byte.
//
// Normalised, because it is nondeterministic or host-specific:
//   - ids and paths: session, workspace and thread ids, the workspace dir
//     (and its realpath);
//   - the shell's own output: only lines the shell printed starting with
//     "@@ " are kept (ANSI stripped, CR dropped), so the prompt, the input
//     echo and line-editor redraws are not recorded;
//   - chunking: terminal_output frames are joined; every other frame is
//     recorded raw, in order;
//   - timing: waits poll for a marker, absence is checked over a window;
//   - createdAt in the sessions listing, the broadcasts' timestamp.
func TestCtWSTerminalGolden(t *testing.T) {
	c := newClient(t)
	rec := &b32Rec{}
	w := ctTermWorkspace(t, c)
	wid := str(w["id"])
	dir := str(w["path"])
	real, _ := filepath.EvalSymlinks(dir)
	th := ctThread(t, c, nil)
	tid := str(th["id"])
	rec.repl = append(rec.repl, real, "<DIR>", dir, "<DIR>", wid, "<WS>", tid, "<THREAD>")
	threads := wsDial(t, "/ws/threads")

	tm := threads.mark()
	// route: POST /api/terminal/create
	res := c.post("/api/terminal/create", map[string]any{"workspaceId": wid, "threadId": tid, "name": "golden"})
	sid := str(res.Obj()["sessionId"])
	t.Cleanup(func() { c.del("/api/terminal/" + esc(sid)) })
	rec.repl = append(rec.repl, sid, "<SID>")
	rec.resp("create", res, false)
	// route: WS /ws/threads
	threads.waitFor(tm, 5*time.Second, "terminal_created", isType("terminal_created"))
	rec.threadFrames(threads, tm, sid)

	// The shell is up (its prompt is out) before anyone attaches, so the
	// replay is the only output frame of the opening.
	// route: GET /api/terminal/:id/output
	eventually(t, 10*time.Second, "the prompt", func() bool {
		return c.get("/api/terminal/" + esc(sid) + "/output?raw=1").Want(200).Obj()["output"] != ""
	})
	time.Sleep(300 * time.Millisecond)
	// route: WS /ws/terminal/:rest
	a := wsDial(t, "/ws/terminal/"+sid)
	a.waitFor(0, 5*time.Second, "replay", isType("terminal_output"))
	rec.opening("a", a, c, sid)

	run := func(ws *ctWS, label, input, until string) {
		t.Helper()
		m := ws.mark()
		ws.send(map[string]any{"type": "input", "data": input})
		eventually(t, 15*time.Second, label, func() bool { return strings.Contains(termText(ws, m), until) })
		rec.line("%s:", label)
		rec.frames(ws, m)
	}
	run(a, "env", "printf '@@ %s|%s|%s|%s\\n' \"$0\" \"$TERM\" \"$PWD\" \"$(pwd -P)\"\n", "@@ /")
	run(a, "multibyte", "printf '@@ %s\\n' \"中文-$((7*6)) é\"\n", "中文-42")
	var bytesIn []int
	for _, b := range []byte("printf '@@ %s\\n' bytes-$((8*8))\n") {
		bytesIn = append(bytesIn, int(b))
	}
	m := a.mark()
	a.send(map[string]any{"type": "input", "data": bytesIn})
	// Ignored: not JSON, an unknown type, input that is not text or bytes.
	if err := a.conn.Write(t.Context(), websocket.MessageText, []byte("{not json")); err != nil {
		t.Fatal(err)
	}
	a.send(map[string]any{"type": "nope"})
	a.send(map[string]any{"type": "input", "data": map[string]any{"x": 1}})
	a.send(map[string]any{"type": "input", "data": "printf '@@ %s\\n' after-$((1+1))\n"})
	eventually(t, 15*time.Second, "byte input", func() bool { return strings.Contains(termText(a, m), "after-2") })
	rec.line("bytes and garbage:")
	rec.frames(a, m)

	// resize: the grid frame, then the size the shell sees.
	m = a.mark()
	a.send(map[string]any{"type": "resize", "cols": 100, "rows": 30})
	a.waitFor(m, 5*time.Second, "100x30", isType("terminal_resize"))
	rec.line("resize 100x30:")
	rec.frames(a, m)
	run(a, "stty", "printf '@@ %s\\n' \"$(stty size)\"\n", "@@ 30 100")

	// A second client: the grid, then the scrollback; the smaller grid wins.
	b := wsDial(t, "/ws/terminal/"+sid)
	b.waitFor(0, 5*time.Second, "replay", isType("terminal_output"))
	rec.opening("b", b, c, sid)
	m, bm := a.mark(), b.mark()
	b.send(map[string]any{"type": "resize", "cols": 90.6, "rows": "20"})
	b.waitFor(bm, 5*time.Second, "90x20", isType("terminal_resize"))
	a.waitFor(m, 5*time.Second, "90x20", isType("terminal_resize"))
	rec.line("b resize 90.6x\"20\": a, then b:")
	rec.frames(a, m)
	rec.frames(b, bm)
	m = b.mark()
	b.send(map[string]any{"type": "resize", "cols": 1, "rows": 10})
	b.send(map[string]any{"type": "resize", "cols": "x"})
	run(b, "refused grids, stty", "printf '@@ %s\\n' \"$(stty size)\"\n", "@@ 20 90")
	shListing(rec, c, sid)
	// b leaves: the PTY grows back to a's grid.
	m = a.mark()
	b.conn.Close(websocket.StatusNormalClosure, "")
	a.waitFor(m, 5*time.Second, "grown back", isType("terminal_resize"))
	rec.line("b closed:")
	rec.frames(a, m)
	eventually(t, 5*time.Second, "listed grid", func() bool { return termListed(t, c, sid)["cols"] == 100.0 })
	shListing(rec, c, sid)

	// Every client gone: the session lives on at the last grid.
	a.conn.Close(websocket.StatusNormalClosure, "")
	time.Sleep(300 * time.Millisecond)
	rec.line("all clients closed:")
	shListing(rec, c, sid)

	// The scrollback limit: 100 000 UTF-16 units.
	d := wsDial(t, "/ws/terminal/"+sid)
	d.waitFor(0, 5*time.Second, "replay", isType("terminal_output"))
	rec.line("d opens: %s", d.rawSince(0)[0])
	run(d, "flood", "head -c 150000 /dev/zero | tr '\\0' x; printf '\\n@@ %s\\n' flood-$((2+3))\n", "flood-5")
	time.Sleep(300 * time.Millisecond)
	e := wsDial(t, "/ws/terminal/"+sid)
	e.waitFor(0, 5*time.Second, "replay", isType("terminal_output"))
	replay := str(e.since(1)[0]["data"])
	n := 0
	for _, r := range replay {
		n++
		if r > 0xffff {
			n++
		}
	}
	xs := strings.Count(replay, "x")
	if runtime.GOOS != "darwin" && xs == 99984 {
		// The replay keeps the last 100000 units: dash's prompt "$ " is 6
		// units shorter than macOS /bin/sh's "sh-3.2$ ", so 6 more x fit.
		xs = 99978
	}
	rec.line("e replay: %d UTF-16 units, %d x, marks %q", n, xs, termMarks(replay))
	e.conn.Close(websocket.StatusNormalClosure, "")

	// exec with a sessionId runs in this session.
	// route: POST /api/terminal/exec
	rec.resp("exec", c.post("/api/terminal/exec", map[string]any{"command": "echo \"exec-$((2*3))\"", "sessionId": sid, "timeout": 20000}), false)

	// exit: every output byte, then terminal_exit; the socket stays open.
	tm = threads.mark()
	m = d.mark()
	d.send(map[string]any{"type": "input", "data": "printf '@@ %s\\n' bye; exit 7\n"})
	d.waitFor(m, 15*time.Second, "terminal_exit", isType("terminal_exit"))
	time.Sleep(500 * time.Millisecond)
	d.send(map[string]any{"type": "input", "data": "echo late\n"})
	time.Sleep(300 * time.Millisecond)
	rec.line("exit:")
	rec.frames(d, m)
	rec.line("  open: %v", wsOpen(d))
	threads.waitFor(tm, 5*time.Second, "terminal_closed", isType("terminal_closed"))
	rec.threadFrames(threads, tm, sid)
	rec.line("listed after exit: %v", termListed(t, c, sid) != nil)
	// route: DELETE /api/terminal/:id
	rec.resp("delete exited", c.del("/api/terminal/"+esc(sid)), false)
	// route: POST /api/terminal/:id/input
	rec.resp("input exited", c.post("/api/terminal/"+esc(sid)+"/input", map[string]any{"data": "x"}), false)

	// A killed session: what its client sees.
	k := c.post("/api/terminal/create", map[string]any{"workspaceId": wid})
	kid := str(k.Obj()["sessionId"])
	rec.repl = append(rec.repl, kid, "<KID>")
	rec.resp("create unnamed", k, false)
	kw := wsDial(t, "/ws/terminal/"+kid)
	kw.waitFor(0, 5*time.Second, "grid", isType("terminal_resize"))
	km := kw.mark()
	rec.resp("delete", c.del("/api/terminal/"+esc(kid)), false)
	time.Sleep(700 * time.Millisecond)
	rec.line("killed:")
	for _, f := range kw.since(km) {
		if f["type"] != "terminal_output" {
			b, _ := json.Marshal(f)
			rec.line("  %s", b)
		}
	}
	rec.line("  open: %v", wsOpen(kw))

	// terminal.shell: the shell a new tab runs (exec keeps the detected one).
	ctPatchSettings(t, c, map[string]any{"terminal": map[string]any{"shell": "/bin/bash"}})
	p := c.post("/api/terminal/create", map[string]any{"workspaceId": wid})
	pid := str(p.Obj()["sessionId"])
	t.Cleanup(func() { c.del("/api/terminal/" + esc(pid)) })
	rec.repl = append(rec.repl, pid, "<PID>")
	pw := wsDial(t, "/ws/terminal/"+pid)
	pw.waitFor(0, 5*time.Second, "grid", isType("terminal_resize"))
	run(pw, "terminal.shell", "printf '@@ %s|%s\\n' \"$0\" \"$TERM\"\n", "@@ /")
	rec.listing(c, pid)
	x := c.post("/api/terminal/exec", map[string]any{"command": "echo \"$0\"", "workspaceId": wid, "timeout": 20000})
	aid := str(x.Obj()["sessionId"])
	t.Cleanup(func() { c.del("/api/terminal/" + esc(aid)) })
	rec.repl = append(rec.repl, aid, "<AID>")
	rec.resp("exec agent", x, false)

	// An unknown session: the error frame, then a close without a status.
	gone := wsDial(t, "/ws/terminal/nope-golden?x=1")
	code, reason := wsaClosed(t, gone, 5*time.Second)
	rec.line("unknown session: %v close %d %q", gone.rawSince(0), code, reason)

	goldenCompare(t, "ws-terminal.golden.txt", rec.lines)
}

var termANSI = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|[\x1b\x9b][[\]()#;?]*(?:\d{1,4}(?:;\d{0,4})*)?[\dA-PR-TZcf-ntqry=><~]|\x1b[=>]`)

var termTimestamp = regexp.MustCompile(`"timestamp":"[^"]*"`)

// termMarks is the lines the shell printed that start with "@@ ".
func termMarks(s string) []string {
	s = strings.ReplaceAll(termANSI.ReplaceAllString(s, ""), "\r", "")
	var out []string
	for _, l := range strings.Split(s, "\n") {
		// A shell without line editing (dash, Linux's /bin/sh) leaves the
		// echo of type-ahead to the tty, so a command typed while the last
		// one ran prints its output after the prompt, on the prompt's line.
		if m := termPrompted.FindStringSubmatch(l); m != nil {
			l = m[1]
		}
		if strings.HasPrefix(l, "@@ ") {
			out = append(out, l)
		}
	}
	return out
}

var termPrompted = regexp.MustCompile(`^[^@\n]*?\$ (@@ .*)$`)

// frames records the frames after mark: the output joined (its "@@ "
// lines), every other frame raw.
func (r *b32Rec) frames(ws *ctWS, mark int) {
	var out strings.Builder
	// Output with no "@@ " line (a prompt redrawn after a resize, which
	// arrives or not depending on timing) is not recorded.
	flush := func() {
		if marks := termMarks(out.String()); len(marks) > 0 {
			r.line("  output %q", marks)
		}
		out.Reset()
	}
	msgs, raws := ws.since(mark), ws.rawSince(mark)
	for i, m := range msgs {
		if m["type"] == "terminal_output" {
			out.WriteString(str(m["data"]))
			continue
		}
		flush()
		r.line("  %s", raws[i])
	}
	flush()
}

// opening records a client's first frames: the grid raw, then whether the
// replay is the session's scrollback.
func (r *b32Rec) opening(label string, ws *ctWS, c *ctClient, sid string) {
	raws := ws.rawSince(0)
	r.line("%s opens: %s", label, raws[0])
	msgs := ws.since(0)
	if len(msgs) > 1 && msgs[1]["type"] == "terminal_output" {
		raw := str(c.get("/api/terminal/" + esc(sid) + "/output?raw=1").Want(200).Obj()["output"])
		r.line("  replay is the scrollback: %v, marks %q", strings.HasSuffix(raw, str(msgs[1]["data"])), termMarks(str(msgs[1]["data"])))
	}
}

func (r *b32Rec) threadFrames(ws *ctWS, mark int, sid string) {
	for _, raw := range ws.rawSince(mark) {
		if strings.Contains(raw, sid) && strings.Contains(raw, `"terminal_`) {
			r.line("threads: %s", termTimestamp.ReplaceAllString(raw, `"timestamp":"<TS>"`))
		}
	}
}

func (r *b32Rec) listing(c *ctClient, sid string) {
	// route: GET /api/terminal/sessions
	b := c.get("/api/terminal/sessions").Want(200)
	for _, s := range b.Obj()["sessions"].([]any) {
		m := s.(map[string]any)
		if m["id"] != sid {
			continue
		}
		m["createdAt"] = "<T>"
		keys := []string{}
		for _, k := range []string{"id", "workspaceId", "threadId", "name", "createdAt", "cols", "rows", "busy", "process"} {
			if v, ok := m[k]; ok {
				keys = append(keys, fmt.Sprintf("%s=%v", k, v))
			}
		}
		r.line("  listed: %s (%d keys)", strings.Join(keys, " "), len(m))
	}
}

func wsOpen(w *ctWS) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err == nil
}

// shListing lists the /bin/sh session. macOS's /bin/sh is bash, so its
// foreground program ("bash") is not the shell it started ("sh") and the
// golden has it busy; where /bin/sh is another shell (dash on Ubuntu) the
// two names match and it is idle.
func shListing(r *b32Rec, c *ctClient, sid string) {
	n := len(r.lines)
	r.listing(c, sid)
	if real, err := filepath.EvalSymlinks("/bin/sh"); err == nil && filepath.Base(real) != "bash" && runtime.GOOS != "darwin" {
		for i := n; i < len(r.lines); i++ {
			r.lines[i] = strings.Replace(r.lines[i], " busy=false (8 keys)", " busy=true process=bash (9 keys)", 1)
		}
	}
}
