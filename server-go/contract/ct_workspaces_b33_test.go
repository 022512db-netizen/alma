//go:build contract

package contract

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// B33's routes, recorded in node mode (CT_UPDATE_GOLDEN=1); go, go-proxy
// and TURNS must match byte for byte. The gh and bun they run are fakes
// the tests write into the sandbox (scripts/contract.sh puts them first);
// only loopback is involved.

func b33Sandbox(t *testing.T) string {
	t.Helper()
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		t.Skip("ALMA_CT_DATA is not set")
	}
	return filepath.Dir(data)
}

// b33Raw sends body as-is, as application/json when ctype is set.
func b33Raw(t *testing.T, c *ctClient, method, path, ctype, body string) *ctResp {
	t.Helper()
	req, err := http.NewRequest(method, c.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	buf.ReadFrom(resp.Body)
	return &ctResp{Status: resp.StatusCode, Header: resp.Header, Body: buf.Bytes(), t: t, what: method + " " + path}
}

func b33WriteExec(t *testing.T, p, script string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(p) })
}

// ---- workspace preview ------------------------------------------------------

func TestCtPreviewB33(t *testing.T) {
	c := newClient(t)
	rec := &b32Rec{}
	cases := []struct {
		name  string
		files map[string]string
	}{
		{"vite", map[string]string{"package.json": `{"devDependencies":{"vite":"5"},"scripts":{"dev":"vite"}}`, "index.html": ""}},
		{"dev", map[string]string{"package.json": `{"dependencies":{"vite":""},"scripts":{"dev":"next dev"}}`}},
		{"static", map[string]string{"index.html": "", "b.htm": "", "a.HTML": "", "docs/z.html": "", "docs/deep/y.html": "", "docs/deep/deeper/no.html": "", ".hidden/no.html": "", "node_modules/no.html": "", "x.html.txt": ""}},
		{"badjson", map[string]string{"package.json": "{bad", "sub/page.html": ""}},
		{"nulljson", map[string]string{"package.json": "null"}},
		{"empty", map[string]string{}},
	}
	for _, tc := range cases {
		dir := filepath.Join(ctTempDir(t), tc.name)
		os.MkdirAll(dir, 0o755)
		for name, content := range tc.files {
			ctWriteFile(t, dir, name, content)
		}
		if tc.name == "static" {
			os.Symlink(filepath.Join(dir, "docs"), filepath.Join(dir, "link"))
		}
		id := str(ctWorkspace(t, c, dir)["id"])
		rec.repl = append(rec.repl, id, "<WS-"+tc.name+">")
		p := "/api/workspaces/" + esc(id) + "/preview/"
		// route: GET /api/workspaces/:id/preview/detect
		rec.resp(tc.name+" detect", c.get(p+"detect"), false)
		// route: GET /api/workspaces/:id/preview/html-files
		rec.resp(tc.name+" html-files", c.get(p+"html-files"), false)
	}
	// A workspace whose folder went away.
	dir := filepath.Join(ctTempDir(t), "gone")
	os.MkdirAll(dir, 0o755)
	ctWriteFile(t, dir, "index.html", "")
	id := str(ctWorkspace(t, c, dir)["id"])
	rec.repl = append(rec.repl, id, "<WS-gone>")
	os.RemoveAll(dir)
	rec.resp("gone detect", c.get("/api/workspaces/"+esc(id)+"/preview/detect"), false)
	rec.resp("gone html-files", c.get("/api/workspaces/"+esc(id)+"/preview/html-files"), false)
	rec.resp("missing detect", c.get("/api/workspaces/ct-no-such-ws/preview/detect"), true)
	rec.resp("missing html-files", c.get("/api/workspaces/ct-no-such-ws/preview/html-files"), true)
	goldenCompare(t, "preview-b33.golden.txt", rec.lines)
}

// ---- workspace GitHub PR routes ---------------------------------------------

const b33FakeGh = `#!/bin/sh
d=$(dirname "$0")
printf '%s\n' "$*" >>"$d/calls"
mode=$(cat "$d/mode" 2>/dev/null)
state=$(cat "$d/state" 2>/dev/null || echo OPEN)
case "$mode" in
fail) printf 'gh: %s failed\n' "$1 $2" >&2; exit 1 ;;
quiet) exit 4 ;;
garbage) printf 'not json'; exit 0 ;;
esac
case "$1 $2" in
"pr view") printf '{"number":7,"url":"http://127.0.0.1:9/o/r/pull/7","title":"T \303\251","body":"b","state":"%s","isDraft":false,"mergeable":"","headRefName":"feat","baseRefName":"main","additions":1,"deletions":2,"changedFiles":3,"reviewDecision":"APPROVED","statusCheckRollup":[{"status":"COMPLETED","conclusion":"FAILURE"}]}\n' "$state" ;;
"pr create") printf 'http://127.0.0.1:9/o/r/pull/7\n' ;;
"pr merge" | "pr close") printf 'done\n' ;;
"run list") printf '[{"databaseId":42,"name":"ci","conclusion":"failure","updatedAt":"x"}]' ;;
"run view") case "$4" in --log-failed) printf '\n step failed \n' ;; esac ;;
*) echo "unknown $*" >&2; exit 2 ;;
esac
`

func TestCtWorkspacesGitHubB33(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	ghdir := filepath.Join(sandbox, "ghbin")
	b33WriteExec(t, filepath.Join(ghdir, "gh"), b33FakeGh)
	for _, f := range []string{"calls", "mode", "state"} {
		f := filepath.Join(ghdir, f)
		t.Cleanup(func() { os.Remove(f) })
	}
	set := func(name, v string) { os.WriteFile(filepath.Join(ghdir, name), []byte(v), 0o644) }

	repo := ctGitRepo(t)
	origin := filepath.Join(filepath.Dir(repo), "origin.git")
	ctGit(t, filepath.Dir(repo), "init", "-q", "--bare", origin)
	ctGit(t, repo, "remote", "add", "origin", origin)
	ctGit(t, repo, "checkout", "-q", "-b", "feat")
	ctGit(t, repo, "push", "-q", "origin", "main", "feat")

	rec := &b32Rec{}
	rec.repl = append(rec.repl, filepath.Dir(repo), "<REPO>", sandbox, "<SANDBOX>")
	id := str(ctWorkspace(t, c, repo)["id"])
	rec.repl = append(rec.repl, id, "<WS>")
	p := "/api/workspaces/" + esc(id) + "/github"
	db := ctDB(t)
	ctExec(t, db, `UPDATE workspaces SET is_worktree = 1, worktree_branch = 'feat' WHERE id = ?`, id)

	step := func(label string, res *ctResp) {
		t.Helper()
		rec.resp(label, res, false)
		calls, _ := os.ReadFile(filepath.Join(ghdir, "calls"))
		os.Remove(filepath.Join(ghdir, "calls"))
		for _, l := range strings.Split(strings.TrimRight(string(calls), "\n"), "\n") {
			if l != "" {
				rec.line("  gh %s", l)
			}
		}
		var num, url, state, base any
		if err := db.QueryRow(`SELECT pr_number, pr_url, pr_state, pr_base_branch FROM workspaces WHERE id = ?`, id).Scan(&num, &url, &state, &base); err != nil {
			t.Fatal(err)
		}
		rec.line("  row %v %v %v %v", num, url, state, base)
	}

	// route: GET /api/workspaces/:id/github/pr
	step("pr by branch", c.get(p+"/pr"))
	// route: GET /api/workspaces/:id/github/pr/refresh
	set("state", "MERGED")
	step("refresh", c.get(p+"/pr/refresh"))
	step("pr by number", c.get(p+"/pr"))
	// route: GET /api/workspaces/:id/github/ci-logs
	step("ci-logs", c.get(p+"/ci-logs"))
	if b, err := os.ReadFile(filepath.Join(repo, ".alma-attachments", "ci-logs", "ci-failure-pr-7.md")); err == nil {
		rec.line("  md %q", regexp.MustCompile(`Generated:\*\* [^\n]+`).ReplaceAllString(string(b), "Generated:** <T>"))
	} else {
		rec.line("  md missing")
	}
	gi, _ := os.ReadFile(filepath.Join(repo, ".gitignore"))
	rec.line("  gitignore %q", gi)
	// route: POST /api/workspaces/:id/github/pr/merge
	step("merge rebase", c.post(p+"/pr/merge", map[string]any{"method": "rebase"}))
	step("merge default", c.post(p+"/pr/merge", map[string]any{}))
	step("merge bad method", c.post(p+"/pr/merge", map[string]any{"method": 5}))
	// route: POST /api/workspaces/:id/github/pr/close
	step("close", c.post(p+"/pr/close", nil))

	set("mode", "quiet")
	step("quiet merge", c.post(p+"/pr/merge", map[string]any{}))
	step("quiet refresh", c.get(p+"/pr/refresh"))
	set("mode", "fail")
	step("fail close", c.post(p+"/pr/close", map[string]any{}))
	step("fail refresh", c.get(p+"/pr/refresh"))
	step("fail ci-logs", c.get(p+"/ci-logs"))
	step("fail pr (clears it)", c.get(p+"/pr"))
	step("fail pr by branch", c.get(p+"/pr"))
	set("mode", "")

	// route: POST /api/workspaces/:id/github/pr
	step("create pushed draft", c.post(p+"/pr", map[string]any{"title": "", "body": "x", "baseBranch": "main", "draft": true}))
	ctWriteFile(t, repo, "a.txt", "a\n")
	ctGit(t, repo, "add", "a.txt")
	ctGit(t, repo, "commit", "-q", "-m", "a")
	step("create unpushed", c.post(p+"/pr", map[string]any{"title": "T", "body": ""}))
	rec.line("origin feat = %s", ctGit(t, origin, "log", "-1", "--format=%s", "feat"))
	set("mode", "garbage")
	step("create garbage url", c.post(p+"/pr", map[string]any{"title": "T"}))
	set("mode", "fail")
	step("create gh fails", c.post(p+"/pr", map[string]any{"title": "T"}))
	set("mode", "")
	ctGit(t, repo, "remote", "set-url", "origin", filepath.Join(filepath.Dir(repo), "nowhere.git"))
	ctWriteFile(t, repo, "b.txt", "b\n")
	ctGit(t, repo, "add", "b.txt")
	ctGit(t, repo, "commit", "-q", "-m", "b")
	step("create push fails", c.post(p+"/pr", map[string]any{"title": "T"}))
	ctGit(t, repo, "remote", "set-url", "origin", origin)
	step("create bad title", c.post(p+"/pr", map[string]any{"title": 5}))
	step("create no body", b33Raw(t, c, "POST", p+"/pr", "", ""))
	ctExec(t, db, `UPDATE workspaces SET worktree_branch = NULL, is_worktree = 0 WHERE id = ?`, id)
	step("create not a worktree", c.post(p+"/pr", map[string]any{"title": "T"}))

	goldenCompare(t, "github-b33.golden.txt", rec.lines)
}

// ---- hooks -----------------------------------------------------------------

func TestCtHooksB33(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	_, cfgPath := ctHooksRestore(t, c)
	rec := &b32Rec{repl: []string{sandbox, "<SANDBOX>"}}
	file := func() {
		b, err := os.ReadFile(cfgPath)
		if err != nil {
			rec.line("  file: missing")
			return
		}
		rec.line("  file: %q", b)
	}
	// A known start: an earlier test may or may not have left hooks.json.
	rec.resp("put start", b33Raw(t, c, "PUT", "/api/hooks", "application/json", `{"config":{"hooks":{}}}`), false)
	file()
	// route: GET /api/hooks
	rec.resp("get", c.get("/api/hooks"), false)
	// route: GET /api/hooks/path
	rec.resp("path", c.get("/api/hooks/path"), false)
	// route: PUT /api/hooks
	for _, body := range []string{`{}`, `{"config":null}`, `{"config":[]}`, `{"config":"x"}`, `{"config":{}}`,
		`{"config":{"hooks":{"tool.willExecute":[{"matcher":"^Bash$","hooks":[{"type":"command","command":"true","timeout":1000}]}]},"extra":"é  "}}`,
		`{"config":{"hooks":[]}}`} {
		rec.resp("put "+body, b33Raw(t, c, "PUT", "/api/hooks", "application/json", body), false)
		file()
	}
	rec.resp("put no body", b33Raw(t, c, "PUT", "/api/hooks", "", ""), false)
	rec.resp("get after", c.get("/api/hooks"), false)
	// route: POST /api/hooks/reload
	ctWriteFile(t, filepath.Dir(cfgPath), filepath.Base(cfgPath), `{"hooks":{"app.willQuit":[]}}`)
	rec.resp("reload", c.post("/api/hooks/reload", nil), true)
	rec.resp("get reloaded", c.get("/api/hooks"), false)
	ctWriteFile(t, filepath.Dir(cfgPath), filepath.Base(cfgPath), `{bad`)
	rec.resp("reload bad file", c.post("/api/hooks/reload", map[string]any{}), false)
	rec.resp("get after bad", c.get("/api/hooks"), false)
	goldenCompare(t, "hooks-b33.golden.txt", rec.lines)
}

// ---- herdr rpc ---------------------------------------------------------------

func TestCtHerdrRPCB33(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	rec := &b32Rec{repl: []string{sandbox, "<SANDBOX>"}}
	// route: POST /api/herdr/rpc
	for _, b := range []struct{ ctype, body string }{
		{"", ""}, {"application/json", `{}`}, {"application/json", `{"method":5}`}, {"application/json", `{"method":""}`},
		{"application/json", `{"method":"pane.kill"}`}, {"application/json", `{"method":"agent.list_all"}`},
		{"application/json", `{"method":"ping"}`}, {"application/json", `{"method":"workspace.list","params":{"x":1}}`},
		{"application/json", `{"method":"pane.send_text","params":null}`}, {"application/json", `[1]`},
		{"text/plain", `{"method":"ping"}`},
	} {
		res := b33Raw(t, c, "POST", "/api/herdr/rpc", b.ctype, b.body)
		// A body with the sandbox path has a length and etag of its own.
		rec.resp(fmt.Sprintf("rpc %s %s", b.ctype, b.body), res, !bytes.Contains(res.Body, []byte(sandbox)))
	}
	goldenCompare(t, "herdr-rpc-b33.golden.txt", rec.lines)
}

// ---- bun ---------------------------------------------------------------------

var (
	b33Times  = regexp.MustCompile(`(\\?"(?:startTime|endTime|duration)\\?":)[0-9]+`)
	b33ExecID = regexp.MustCompile(`exec-[0-9]+-[0-9a-f]{8}`)
)

func b33BunNorm(s string) string {
	return b33ExecID.ReplaceAllString(b33Times.ReplaceAllString(s, "${1}<N>"), "<EXEC>")
}

// b33Frames reads n text frames from /ws/bun/<id>, then checks nothing
// else arrives for a moment (the socket stays open).
func b33Frames(t *testing.T, conn *websocket.Conn, n int) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out []string
	for range n {
		_, b, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("ws read: %v (after %q)", err, out)
		}
		out = append(out, b33BunNorm(string(b)))
	}
	qctx, qcancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer qcancel()
	if _, b, err := conn.Read(qctx); err == nil {
		t.Fatalf("ws: unexpected frame %s", b)
	} else if qctx.Err() == nil {
		t.Fatalf("ws closed: %v", err)
	}
	return out
}

func b33DialBun(t *testing.T, id string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ctBase, "http")+"/ws/bun/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func TestCtBunB33(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	rec := &b32Rec{repl: []string{sandbox, "<SANDBOX>"}}
	line := func(label string, res *ctResp) {
		t.Helper()
		rec.line("%s -> %d %s", label, res.Status, b33BunNorm(rec.norm(string(res.Body))))
	}
	// No bun yet.
	// route: GET /api/bun/status
	line("status none", c.get("/api/bun/status"))
	// route: POST /api/bun/execute
	line("execute none", c.post("/api/bun/execute", map[string]any{"code": "echo x"}))
	for _, b := range []struct{ ctype, body string }{
		{"application/json", `{}`}, {"application/json", `{"code":""}`}, {"application/json", `{"code":["x"]}`},
		{"application/json", `{"code":false}`},
	} {
		line("execute "+b.body, b33Raw(t, c, "POST", "/api/bun/execute", b.ctype, b.body))
	}

	// A fake bun: `bun run <script>` runs the script with sh.
	b33WriteExec(t, filepath.Join(sandbox, "bun", "bun"), "#!/bin/sh\nexec /bin/sh \"$2\"\n")
	line("status fake", c.get("/api/bun/status"))

	wait := func(id string) *ctResp {
		t.Helper()
		var r *ctResp
		eventually(t, 30*time.Second, "bun execution "+id, func() bool {
			r = c.get("/api/bun/executions/" + esc(id))
			return r.Status == 200 && bytes.Contains(r.Body, []byte(`"result"`))
		})
		return r
	}
	start := func(label string, body map[string]any) string {
		t.Helper()
		r := c.post("/api/bun/execute", body)
		line(label, r)
		return str(r.Want(200).Obj()["executionId"])
	}

	// Live output over the socket, then the exit.
	id := start("execute live", map[string]any{"code": "sleep 1\necho one\nsleep 0.3\necho two >&2\nexit 3\n", "language": "javascript"})
	// route: WS /ws/bun/:rest
	ws := b33DialBun(t, id)
	// route: GET /api/bun/executions/:id
	running := c.get("/api/bun/executions/" + esc(id))
	line("running", running)
	frames := b33Frames(t, ws, 3)
	for _, f := range frames {
		rec.line("  ws %s", f)
	}
	line("done", wait(id))
	for _, f := range b33Frames(t, b33DialBun(t, id), 1) {
		rec.line("  late ws %s", f)
	}
	// route: DELETE /api/bun/executions/:id
	line("cancel done", c.del("/api/bun/executions/"+esc(id)))

	id = start("execute ok", map[string]any{"code": "printf 'é€'\n", "language": "python", "timeout": "5"})
	line("ok", wait(id))

	id = start("execute timeout", map[string]any{"code": "exec sleep 30\n", "timeout": 300})
	line("timeout", wait(id))

	id = start("execute cancel", map[string]any{"code": "exec sleep 30\n"})
	line("cancel", c.del("/api/bun/executions/"+esc(id)))
	line("cancelled", wait(id))

	line("get unknown", c.get("/api/bun/executions/exec-1-00000000"))
	line("cancel unknown", c.del("/api/bun/executions/exec-1-00000000"))
	goldenCompare(t, "bun-b33.golden.txt", rec.lines)
}
