//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestCtTerminalCwdGolden: POST /api/terminal/create's optional cwd
// (workspaceResolvePath.ts terminalCwdWithin), recorded in node mode
// (CT_UPDATE_GOLDEN=1, node-pty); go and go-proxy must match. The
// workspace is added by a symlinked path, so each leg records the folder
// the shell started in both as $PWD (the spelling it was given: node-pty
// sets env.PWD = cwd) and as `pwd -P`. A cwd that is not a string, blank,
// relative, outside the workspace (lexically: the realpath spelling of a
// subfolder is outside), a file or missing starts in the workspace itself.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtTerminalCwdGolden sh scripts/contract.sh node
//	CT_RUN=TestCtTerminalCwdGolden sh scripts/contract.sh go
func TestCtTerminalCwdGolden(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell and symlinks")
	}
	c := newClient(t)
	rec := &b32Rec{}
	base := ctTempDir(t)
	real := filepath.Join(base, "real")
	link := filepath.Join(base, "link")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(real, "sub", "deep"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(real, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(real, "out")); err != nil {
		t.Fatal(err)
	}
	w := c.post("/api/workspaces", map[string]any{"path": link, "name": "ct-term-cwd"}).Want(201).Obj()
	wid := str(w["id"])
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(wid)) })
	rec.repl = append(rec.repl, real, "<REAL>", link, "<LINK>", base, "<BASE>", wid, "<WS>")

	legs := []struct {
		label string
		cwd   any
		set   bool
	}{
		{"absent", nil, false},
		{"null", nil, true},
		{"42", 42, true},
		{"empty", "", true},
		{"blank", " \t", true},
		{"subfolder", filepath.Join(link, "sub"), true},
		{"subfolder/", filepath.Join(link, "sub") + "/", true},
		{"padded", "  " + filepath.Join(link, "sub", "deep") + " ", true},
		{"sub/..", filepath.Join(link, "sub") + "/..", true},
		{"sub/./deep//", filepath.Join(link, "sub") + "/./deep//", true},
		{"root", link, true},
		{"relative", "sub", true},
		{"realpath spelling", filepath.Join(real, "sub"), true},
		{"outside", outside, true},
		{"escape", link + "/../outside", true},
		{"symlink out", filepath.Join(link, "out"), true},
		{"file", filepath.Join(link, "f"), true},
		{"missing", filepath.Join(link, "nope"), true},
		{"nul", filepath.Join(link, "sub") + "\x00", true},
	}
	for i, leg := range legs {
		body := map[string]any{"workspaceId": wid, "name": "cwd"}
		if leg.set {
			body["cwd"] = leg.cwd
		}
		// route: POST /api/terminal/create
		res := c.post("/api/terminal/create", body)
		sid := str(res.Obj()["sessionId"])
		if sid == "" {
			rec.resp(leg.label, res, false)
			continue
		}
		rec.repl = append(rec.repl, sid, "<SID>")
		t.Cleanup(func() { c.del("/api/terminal/" + esc(sid)) })
		rec.resp(leg.label, res, false)
		// route: GET /api/terminal/:id/output
		eventually(t, 10*time.Second, leg.label+" prompt", func() bool {
			return c.get("/api/terminal/" + esc(sid) + "/output?raw=1").Want(200).Obj()["output"] != ""
		})
		time.Sleep(200 * time.Millisecond)
		// route: WS /ws/terminal/:rest
		ws := wsDial(t, "/ws/terminal/"+sid)
		ws.waitFor(0, 5*time.Second, "grid", isType("terminal_resize"))
		m := ws.mark()
		ws.send(map[string]any{"type": "input", "data": "printf '@@ %s|%s|%s\\n' \"$PWD\" \"$(pwd -P)\" \"e$((40+" + itoa(i) + "))\"\n"})
		end := "|e" + itoa(40+i)
		eventually(t, 15*time.Second, leg.label+" marks", func() bool { return strings.Contains(termText(ws, m), end) })
		marks := termMarks(termText(ws, m))
		rec.line("  %q", marks)
		ws.conn.Close(websocket.StatusNormalClosure, "")
		c.del("/api/terminal/" + esc(sid))
	}
	goldenCompare(t, "terminal-cwd.golden.txt", rec.lines)
}
