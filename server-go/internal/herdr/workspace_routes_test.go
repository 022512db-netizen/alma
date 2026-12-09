package herdr

import (
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestWorkspaceRoutes(t *testing.T) {
	defer func(h func(string) string) { hostDir = h }(hostDir)
	hostDir = func(string) string { return "" }
	dir, home := t.TempDir(), t.TempDir()
	snap := jobj(t, `{"workspaces":[{"workspace_id":"w1","label":"app"}],
		"tabs":[{"tab_id":"w1:t1","workspace_id":"w1"}],
		"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":null,"cwd":"/code/app"}]}`)
	r, _ := routeRuntime(t, dir, home, snap, func(int) {})
	reg := router.New("")
	s := &Service{DataDir: dir, Hub: newHub().hub, Runtime: r}
	s.Register(reg)

	// More folders.
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/workspace-dirs", "", 200), `{"workspaces":{}}`)
	wantJSON(t, routetest.Obj(t, reg, "PUT", "/api/herdr/workspace-dirs", `{"dirs":[]}`, 400), `{"error":{"code":"bad_request","message":"workspace is required"}}`)
	wantJSON(t, routetest.Obj(t, reg, "PUT", "/api/herdr/workspace-dirs", `{"workspace":"w1","dirs":"/code/lib"}`, 400),
		`{"error":{"code":"bad_request","message":"dirs must be an array of folder paths"}}`)
	if runtime.GOOS != "windows" {
		// Its own folder and repeats left out.
		wantJSON(t, routetest.Obj(t, reg, "PUT", "/api/herdr/workspace-dirs", `{"workspace":"w1","dirs":["/code/lib","/code/app","/code/lib/"]}`, 200),
			`{"workspace":"w1","dirs":["/code/lib"]}`)
		wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/workspace-dirs", "", 200), `{"workspaces":{"w1":["/code/lib"]}}`)
		if got := r.Router.Dirs.Get("w1"); len(got) != 1 {
			t.Fatal(got)
		}
	}
	wantJSON(t, routetest.Obj(t, reg, "PUT", "/api/herdr/workspace-dirs", `{"workspace":"w1","dirs":[]}`, 200), `{"workspace":"w1","dirs":[]}`)
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/workspace-dirs", "", 200), `{"workspaces":{}}`)

	// The worktree setting.
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/worktree-settings", "", 400), `{"error":{"code":"bad_request","message":"workspace is required"}}`)
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/worktree-settings?workspace=w1", "", 200), `{"workspace":"w1","on":false,"base":null}`)
	wantJSON(t, routetest.Obj(t, reg, "PUT", "/api/herdr/worktree-settings", `{"on":true}`, 400), `{"error":{"code":"bad_request","message":"workspace is required"}}`)
	wantJSON(t, routetest.Obj(t, reg, "PUT", "/api/herdr/worktree-settings", `{"workspace":"w1","on":true,"base":"  main "}`, 200), `{"workspace":"w1","on":true,"base":"main"}`)
	got := routetest.Obj(t, reg, "PUT", "/api/herdr/worktree-settings", `{"workspace":"w1","on":false,"base":"-rf"}`, 400)
	if !strings.Contains(js(got), "isn’t a branch name") {
		t.Fatal(js(got))
	}
	// Nothing changed by the bad one; on alone keeps the base, null clears it.
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/worktree-settings?workspace=w1", "", 200), `{"workspace":"w1","on":true,"base":"main"}`)
	wantJSON(t, routetest.Obj(t, reg, "PUT", "/api/herdr/worktree-settings", `{"workspace":"w1","on":"yes"}`, 200), `{"workspace":"w1","on":true,"base":"main"}`)
	wantJSON(t, routetest.Obj(t, reg, "PUT", "/api/herdr/worktree-settings", `{"workspace":"w1","base":null}`, 200), `{"workspace":"w1","on":true,"base":null}`)
}

func TestWorkspaceRoutesMirrorNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, line := range []string{
		"res.json({ workspaces: svc.workspaceDirs.all() });",
		"if (typeof workspace !== 'string' || !workspace) return res.status(400).json({ error: { code: 'bad_request', message: 'workspace is required' } });",
		"list = normalizeWorkspaceDirs(dirs, ws?.folder ?? null);",
		"list = svc.workspaceDirs.set(workspace, list);\n        svc.hub.redecorate();\n        res.json({ workspace, dirs: list });",
		"const workspace = typeof req.query.workspace === 'string' ? req.query.workspace : '';",
		"res.json({ workspace, ...(svc.worktrees.get(workspace, folder?.cwd) ?? { on: false, base: null }) });",
		"patch = { ...(typeof on === 'boolean' ? { on } : {}), ...(base === undefined ? {} : { base: normalizeBase(base) }) };",
		"const set = svc.worktrees.set(workspace, patch, svc.workspaceFolder(workspace)?.cwd);\n        svc.hub.redecorate();\n        res.json({ workspace, ...set });",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("index.ts no longer has %q", line)
		}
	}
}
