//go:build contract

package contract

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCtWorkspacesResolvePath: a folder's workspace for a dock opened on a
// folder (a herdr chat's pane cwd). The git top level of a subfolder; a
// hidden, non-temporary row the first time and the same row after; an
// existing project as it is; a hidden row promoted by POST /api/workspaces.
func TestCtWorkspacesResolvePath(t *testing.T) {
	c := newClient(t)

	// route: POST /api/workspaces/resolve-path
	wsWantErr(t, c.post("/api/workspaces/resolve-path", map[string]any{}), 400, "path is required")
	wsWantErr(t, c.post("/api/workspaces/resolve-path", map[string]any{"path": "rel/dir"}), 400, "path must be absolute")
	missing := filepath.Join(ctTempDir(t), "no-such-folder")
	wsWantErr(t, c.post("/api/workspaces/resolve-path", map[string]any{"path": missing}), 404, "Folder not found")

	repo := ctTempDir(t)
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	w := c.post("/api/workspaces/resolve-path", map[string]any{"path": sub + string(filepath.Separator)}).Want(200).Obj()
	assertShape(t, "resolved workspace", w, workspaceShape)
	id := str(w["id"])
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(id)) })
	if w["path"] != repo || w["name"] != filepath.Base(repo) || w["isTemporary"] != false || w["showInList"] != false {
		t.Fatalf("resolved workspace = %v, want the repo %s, hidden and not temporary", w, repo)
	}
	if containsID(c.get("/api/workspaces").Want(200).Arr(), id) {
		t.Fatal("a resolved folder's row is in the project list")
	}
	again := c.post("/api/workspaces/resolve-path", map[string]any{"path": repo}).Want(200).Obj()
	if again["id"] != id {
		t.Fatalf("second resolve = %v, want the row %s", again["id"], id)
	}

	// The hidden row becomes the project when the folder is added as one.
	shown := c.post("/api/workspaces", map[string]any{"path": repo, "name": "ct-shown"}).Want(200).Obj()
	if shown["id"] != id || shown["showInList"] != true || shown["name"] != "ct-shown" {
		t.Fatalf("adding the folder = %v, want row %s shown", shown, id)
	}
	if !containsID(c.get("/api/workspaces").Want(200).Arr(), id) {
		t.Fatal("promoted row missing from the project list")
	}

	// A project is returned as it is.
	plain := ctTempDir(t)
	p := c.post("/api/workspaces", map[string]any{"path": plain, "name": "ct-plain"}).Want(201).Obj()
	pid := str(p["id"])
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(pid)) })
	r := c.post("/api/workspaces/resolve-path", map[string]any{"path": plain}).Want(200).Obj()
	if r["id"] != pid || r["showInList"] != true {
		t.Fatalf("resolving a project = %v, want %s unchanged", r, pid)
	}
}
