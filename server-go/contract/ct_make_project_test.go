//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Turn into project (Discord: jym, Lifesign). A chat without a project works
// in a hidden per-chat session workspace (isSession, not isTemporary); Turn
// into project keeps that row as a listed project, and with a folder picked
// the chat's files move there.

// ctSessionWorkspace is a hidden per-chat session workspace in a fresh
// folder with outputs/, work/ and tmp/ and a file in each of outputs/,
// work/ and the root.
func ctSessionWorkspace(t *testing.T, c *ctClient) (map[string]any, string) {
	t.Helper()
	dir := filepath.Join(ctTempDir(t), "2026-11-24", "pixel-garden")
	ctWriteFile(t, dir, "outputs/report.md", "report")
	ctWriteFile(t, dir, "work/site/index.html", "<h1>garden</h1>")
	ctWriteFile(t, dir, "notes.txt", "notes")
	if err := os.MkdirAll(filepath.Join(dir, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	w := ctWorkspace(t, c, dir)
	c.put("/api/workspaces/"+esc(str(w["id"])), map[string]any{"isSession": true, "isTemporary": false, "showInList": false}).Want(200)
	return w, dir
}

func ctListed(c *ctClient, id string) map[string]any {
	for _, v := range c.get("/api/workspaces").Arr() {
		if m, _ := v.(map[string]any); m != nil && str(m["id"]) == id {
			return m
		}
	}
	return nil
}

func TestCtMakeProjectKeepsFolder(t *testing.T) {
	c := newClient(t)
	// route: POST /api/workspaces/:id/make-project
	wsWantErr(t, c.post("/api/workspaces/ct-no-such-ws/make-project", map[string]any{}), 404, "Workspace not found")
	proj := ctWorkspace(t, c, ctTempDir(t))
	r := c.post("/api/workspaces/"+esc(str(proj["id"]))+"/make-project", map[string]any{"name": "X"})
	wsWantErr(t, r, 409, "This chat already has a project.")
	if code := str(r.Obj()["code"]); code != "not_chat_folder" {
		t.Fatalf("code %q", code)
	}

	w, dir := ctSessionWorkspace(t, c)
	id := str(w["id"])
	if ctListed(c, id) != nil {
		t.Fatal("a session workspace is listed")
	}
	wsWantErr(t, c.post("/api/workspaces/"+esc(id)+"/make-project", map[string]any{"name": "  "}), 400, "Project name cannot be empty")
	sock := wsDial(t, "/ws/threads")
	mark := sock.mark()
	out := c.post("/api/workspaces/"+esc(id)+"/make-project", map[string]any{"name": "  Pixel garden "}).Want(200).Obj()
	assertShape(t, "make-project", out, obj{"workspace": obj{"id": id, "path": dir, "name": "Pixel garden", "isSession": false, "isTemporary": false, "showInList": true}, "moved": "number", "left": arr{}})
	sock.waitFor(mark, 10*time.Second, "workspace_updated", wsEvent("workspace_updated", id))
	if l := ctListed(c, id); l == nil || str(l["name"]) != "Pixel garden" {
		t.Fatalf("not listed as a project: %v", l)
	}
	for _, f := range []string{"outputs/report.md", "work/site/index.html", "notes.txt"} {
		if _, ok := ctReadFile(t, dir, f); !ok {
			t.Fatalf("%s is gone", f)
		}
	}
	wsWantErr(t, c.post("/api/workspaces/"+esc(id)+"/make-project", map[string]any{"name": "Again"}), 409, "This chat already has a project.")
}

func TestCtMakeProjectMovesToFolder(t *testing.T) {
	c := newClient(t)
	// route: POST /api/workspaces/:id/make-project
	w, dir := ctSessionWorkspace(t, c)
	id := str(w["id"])
	p := "/api/workspaces/" + esc(id) + "/make-project"

	wsWantErr(t, c.post(p, map[string]any{"path": "relative/dir"}), 400, "Choose a folder")
	wsWantErr(t, c.post(p, map[string]any{"path": filepath.Join(dir, "outputs", "x")}), 400, "Choose a folder outside the chat's folder")
	other := ctWorkspace(t, c, ctTempDir(t))
	wsWantErr(t, c.post(p, map[string]any{"path": str(other["path"])}), 409, "Workspace with this path already exists")

	target := filepath.Join(ctTempDir(t), "Garden")
	ctWriteFile(t, target, "outputs/report.md", "the user's own")
	out := c.post(p, map[string]any{"path": target}).Want(200).Obj()
	assertShape(t, "make-project", out, obj{"workspace": obj{"id": id, "path": target, "name": "Garden", "isSession": false, "isTemporary": false, "showInList": true}, "moved": "number", "left": arr{}})
	if l, _ := out["left"].([]any); len(l) != 0 {
		t.Fatalf("left behind: %v", l)
	}
	for f, want := range map[string]string{
		"outputs/report.md":    "the user's own",
		"outputs/report 2.md":  "report",
		"work/site/index.html": "<h1>garden</h1>",
		"notes.txt":            "notes",
	} {
		if got, ok := ctReadFile(t, target, f); !ok || got != want {
			t.Fatalf("%s = %q (%v), want %q", f, got, ok, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(target, "tmp")); err == nil {
		t.Fatal("the empty tmp/ scaffold was carried over")
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Lstat(dir); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("the old folder is not a link to the new one: %v %v", fi, err)
		}
	}
	if l := ctListed(c, id); l == nil || str(l["path"]) != target {
		t.Fatalf("not listed at the new folder: %v", l)
	}
}
