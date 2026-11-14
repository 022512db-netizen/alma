//go:build contract

package contract

import (
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// B73: the preview servers, recorded once in node mode and shared by every
// mode. A static workspace (the built-in server's pages, headers and
// errors), one HTML file served on its own, a dev script under a fake bun
// (install, start, the status socket's events, stop), a server that exits
// before it is ready, a failing install and an empty folder. Ports and pids
// are replaced by names.
func TestCtPreviewB73(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	rec := &b32Rec{repl: []string{sandbox, "<SANDBOX>"}}
	portRE := regexp.MustCompile(`(localhost:|127\.0\.0\.1:|"port":)\d+`)
	pidRE := regexp.MustCompile(`"pid":\d+`)
	norm := func(s string) string {
		return pidRE.ReplaceAllString(portRE.ReplaceAllString(rec.norm(s), "${1}<PORT>"), `"pid":<PID>`)
	}
	line := func(label string, res *ctResp) {
		t.Helper()
		rec.lines = append(rec.lines, norm(label+" -> "+itoa(res.Status)+" "+string(res.Body)))
	}
	workspace := func(name string, files map[string]string) (string, string) {
		t.Helper()
		dir := ctTempDir(t)
		for f, body := range files {
			ctWriteFile(t, dir, f, body)
		}
		id := str(ctWorkspace(t, c, dir)["id"])
		rec.repl = append(rec.repl, dir, "<"+name+">", id, "<"+name+"-ID>")
		p := "/api/workspaces/" + esc(id) + "/preview/"
		t.Cleanup(func() { c.post(p+"stop", map[string]any{}) })
		return id, p
	}
	events := func(label string, w *ctWS, mark int, until func(map[string]any) bool) {
		t.Helper()
		w.waitFor(mark, 30*time.Second, label, until)
		for _, m := range w.since(mark) {
			rec.lines = append(rec.lines, norm("  ws "+label+": "+jsonStr(m)))
			if until(m) {
				break
			}
		}
	}
	status := func(want string) func(map[string]any) bool {
		return func(m map[string]any) bool { return m["type"] == "preview_status" && m["status"] == want }
	}
	fetch := func(label, method, u string) {
		t.Helper()
		req, _ := http.NewRequest(method, u, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		rec.lines = append(rec.lines, norm(label+" -> "+itoa(resp.StatusCode)+" "+string(body)))
		for _, k := range []string{"Content-Type", "Cache-Control", "Access-Control-Allow-Origin", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers"} {
			rec.lines = append(rec.lines, "  "+k+": "+strings.Join(resp.Header.Values(k), ","))
		}
	}

	// route: POST /api/workspaces/:id/preview/start
	line("start missing", c.post("/api/workspaces/ct-b73-none/preview/start", map[string]any{}))
	// route: POST /api/workspaces/:id/preview/stop
	line("stop missing", c.post("/api/workspaces/ct-b73-none/preview/stop", map[string]any{}))

	// A static site.
	sid, sp := workspace("STATIC", map[string]string{
		"index.html":  "<html><head><title>b73</title></head><body>home</body></html>",
		"sub/a b.htm": "<body class=\"x\">sub page</body>",
		"s.css":       "a{}",
		"x.unknown":   "raw",
	})
	// route: WS /ws/preview/:rest
	sws := wsDial(t, "/ws/preview/"+sid)
	mark := sws.mark()
	res := c.post(sp+"start", map[string]any{})
	line("start static", res)
	info := res.Obj()
	events("static start", sws, mark, status("running"))
	base := "http://127.0.0.1:" + strings.TrimPrefix(str(info["url"]), "http://localhost:")
	fetch("GET /", "GET", base+"/?q=1")
	fetch("GET /sub/a%20b.htm", "GET", base+"/sub/a%20b.htm")
	fetch("GET /s.css", "GET", base+"/s.css")
	fetch("GET /x.unknown", "GET", base+"/x.unknown")
	fetch("GET /deep/route", "GET", base+"/deep/route")
	fetch("GET /s.css/", "GET", base+"/s.css/")
	fetch("GET bad escape", "GET", base+"/%E0%A4")
	fetch("OPTIONS", "OPTIONS", base+"/s.css")
	// route: GET /api/workspaces/:id/preview/status
	line("status static", c.get(sp+"status"))
	late := wsDial(t, "/ws/preview/"+sid)
	events("late subscriber", late, 0, status("running"))
	// Starting again replaces the running server.
	mark = sws.mark()
	line("restart one file", c.post(sp+"start", map[string]any{"staticOnly": true, "entryFile": "sub/a b.htm"}))
	events("restart", sws, mark, status("running"))
	line("start bad entry", c.post(sp+"start", map[string]any{"staticOnly": true, "entryFile": 5}))
	line("status after bad entry", c.get(sp+"status"))
	line("stop static", c.post(sp+"stop", map[string]any{}))
	line("stop again", c.post(sp+"stop", map[string]any{}))
	line("status stopped", c.get(sp+"status"))

	// A dev script under the fake bun.
	b33WriteExec(t, filepath.Join(sandbox, "bun", "bun"), "#!/bin/sh\n"+
		"if [ \"$1\" = install ]; then echo b73-installed; exit 0; fi\n"+
		"printf '\\033[32mb73 dev\\033[0m PORT=%s CI=%s BROWSER=%s\\n' \"$PORT\" \"$CI\" \"$BROWSER\"\n"+
		"sleep 0.2\necho \"ready on http://localhost:$4/\"\nexec sleep 60\n")
	did, dp := workspace("DEV", map[string]string{"package.json": `{"scripts":{"dev":"x"}}`})
	dws := wsDial(t, "/ws/preview/"+did)
	mark = dws.mark()
	line("start dev", c.post(dp+"start", map[string]any{}))
	events("dev start", dws, mark, status("running"))
	line("status dev", c.get(dp+"status"))
	mark = dws.mark()
	line("stop dev", c.post(dp+"stop", map[string]any{}))
	events("dev stop", dws, mark, func(m map[string]any) bool { return m["status"] == "stopped" && m["pid"] == nil })
	line("status dev stopped", c.get(dp+"status"))

	// It exits before it is ready.
	b33WriteExec(t, filepath.Join(sandbox, "bun", "bun"), "#!/bin/sh\n[ \"$1\" = install ] && exit 0\necho b73 broken; exit 3\n")
	mark = dws.mark()
	line("start dev exits", c.post(dp+"start", map[string]any{}))
	events("dev exits", dws, mark, status("error"))
	line("status dev exited", c.get(dp+"status"))

	// The install fails.
	b33WriteExec(t, filepath.Join(sandbox, "bun", "bun"), "#!/bin/sh\necho b73 install out\nsleep 0.2\necho b73 install err >&2\nsleep 0.2\nexit 2\n")
	mark = dws.mark()
	line("start install fails", c.post(dp+"start", map[string]any{}))
	events("install fails", dws, mark, status("error"))

	// Nothing to preview.
	eid, ep := workspace("EMPTY", nil)
	ews := wsDial(t, "/ws/preview/"+eid)
	mark = ews.mark()
	line("start empty", c.post(ep+"start", map[string]any{"entryFile": ""}))
	events("empty", ews, mark, status("error"))
	line("stop empty", c.post(ep+"stop", map[string]any{}))
	goldenCompare(t, "preview-b73.golden.txt", rec.lines)
}
