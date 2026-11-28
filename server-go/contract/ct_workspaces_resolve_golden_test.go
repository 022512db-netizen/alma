//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCtWorkspacesResolveGolden: POST /api/workspaces/resolve-path
// (workspaceResolvePath.ts resolveWorkspaceForPath) and the hidden row's
// promotion by POST /api/workspaces, recorded byte for byte in node mode
// (CT_UPDATE_GOLDEN=1); go and go-proxy must match. Every refusal's status
// and body; a subfolder of a git repo (by its own path, with a trailing
// slash, through a symlink, with "..") and a folder outside git; the
// workspace rows as written, and the workspace_created frame of the
// promotion. Paths, ids and ISO times are replaced.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtWorkspacesResolveGolden sh scripts/contract.sh node
//	CT_RUN=TestCtWorkspacesResolveGolden sh scripts/contract.sh go
func TestCtWorkspacesResolveGolden(t *testing.T) {
	c := newClient(t)
	rec := &b32Rec{}
	base := ctTempDir(t)
	repo := filepath.Join(base, "repo")
	sub := filepath.Join(repo, "a", "b")
	link := filepath.Join(base, "link")
	plain := filepath.Join(base, "plain")
	for _, d := range []string{sub, plain} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(base, "file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(repo, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	rec.repl = append(rec.repl, repo, "<REPO>", link, "<LINK>", plain, "<PLAIN>", base, "<BASE>")

	ids := map[string]bool{}
	record := func(label string, res *ctResp) map[string]any {
		t.Helper()
		var m map[string]any
		_ = json.Unmarshal(res.Body, &m)
		for _, o := range []any{m, m["workspace"]} {
			if w, ok := o.(map[string]any); ok {
				if id := str(w["id"]); id != "" && !ids[id] {
					ids[id] = true
					rec.repl = append(rec.repl, id, fmt.Sprintf("<W%d>", len(ids)))
					t.Cleanup(func() { c.del("/api/workspaces/" + esc(id)) })
				}
			}
		}
		rec.line("%s -> %d %s", label, res.Status, g9ISO.ReplaceAllString(rec.norm(string(res.Body)), "<ISO>"))
		return m
	}
	resolve := func(label string, body any) map[string]any {
		t.Helper()
		// route: POST /api/workspaces/resolve-path
		return record("resolve "+label, c.post("/api/workspaces/resolve-path", body))
	}

	resolve("{}", map[string]any{})
	resolve("42", map[string]any{"path": 42})
	resolve("empty", map[string]any{"path": ""})
	resolve("blank", map[string]any{"path": "  \t "})
	resolve("nul", map[string]any{"path": sub + "\x00"})
	resolve("relative", map[string]any{"path": "rel/dir"})
	resolve("dot relative", map[string]any{"path": "./" + filepath.Base(sub)})
	resolve("missing", map[string]any{"path": filepath.Join(base, "no-such-folder")})
	resolve("file", map[string]any{"path": filepath.Join(base, "file")})

	first := resolve("subfolder/", map[string]any{"path": sub + string(filepath.Separator)})
	resolve("repo", map[string]any{"path": repo})
	resolve("subfolder/.. padded", map[string]any{"path": "  " + filepath.Join(sub, "..") + string(filepath.Separator) + ".. "})
	resolve("through the symlink", map[string]any{"path": filepath.Join(link, "a", "b")})
	resolve("plain", map[string]any{"path": plain})
	resolve("plain again", map[string]any{"path": plain + string(filepath.Separator)})

	// The hidden row becomes the project it is added as, once.
	threads := wsDial(t, "/ws/threads")
	m := threads.mark()
	id := str(first["id"])
	// route: POST /api/workspaces
	record("add repo", c.post("/api/workspaces", map[string]any{"path": repo, "name": "ct-shown"}))
	threads.waitFor(m, 5*time.Second, "workspace_created", func(f map[string]any) bool {
		return f["type"] == "workspace_created" && strings.Contains(string(mustJSON(f)), id)
	})
	for _, raw := range threads.rawSince(m) {
		if strings.Contains(raw, `"workspace_created"`) && strings.Contains(raw, id) {
			rec.line("threads: %s", g9ISO.ReplaceAllString(rec.norm(raw), "<ISO>"))
		}
	}
	record("add repo again", c.post("/api/workspaces", map[string]any{"path": repo, "name": "ct-again"}))
	resolve("repo, now a project", map[string]any{"path": sub})
	// A hidden row added without a name is refused before it is looked up.
	record("add plain, no name", c.post("/api/workspaces", map[string]any{"path": plain}))

	goldenCompare(t, "workspaces-resolve.golden.txt", rec.lines)
}
