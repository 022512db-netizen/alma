//go:build contract

package contract

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Workspaces: CRUD, the file tree, git (local repos made in the test, a
// local bare repo as the remote), worktrees, the static preview server,
// GitHub routes (offline contract only: no gh call is made), project card,
// project config, consult/draft (mock LLM) and pinned references.

var workspaceShape = obj{
	"id": "string", "path": "string", "name": "string", "icon": "string|null", "remoteHostId": "string|null",
	"isTemporary": "bool", "showInList": "bool", "isSession": "bool", "isWorktree": "bool",
	"parentWorkspaceId": "string|null", "worktreeBranch": "string|null", "autoWorktree": "bool",
	"autoWorktreeBaseBranch": "string|null", "prNumber": "number|null", "prUrl": "string|null",
	"prState": "string|null", "prBaseBranch": "string|null", "pinnedReferences": "string|null",
	"projectCard": "string|null", "projectConfig": "string|null", "archivedAt": "string|null",
	"additionalPaths": "string|null", "createdAt": "string", "updatedAt": "string",
}

var gitStatusShape = obj{
	"isGitRepo": "bool", "branch": "string|null", "upstream": "string|null", "ahead": "number", "behind": "number",
	"staged":     arr{obj{"path": "string", "status": "string", "staged": "bool"}},
	"unstaged":   arr{obj{"path": "string", "status": "string", "staged": "bool"}},
	"conflicted": arr{obj{"path": "string", "status": "string", "staged": "bool"}},
}

var gitCommitShape = obj{
	"hash": "string", "shortHash": "string", "message": "string", "author": "string",
	"authorEmail": "string", "date": "string", "parentHashes": arr{"string"},
}

// wsEvent matches a /ws/threads broadcast of type typ whose data.id is id.
func wsEvent(typ, id string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["type"] == typ && dig(m, "data", "id") == id }
}

// gitEntry returns the status entry for path in list (nil when absent).
func gitEntry(list any, path string) map[string]any {
	a, _ := list.([]any)
	for _, x := range a {
		if m, _ := x.(map[string]any); str(m["path"]) == path {
			return m
		}
	}
	return nil
}

// wantEmpty fails unless v is an empty JSON array (arr{} in a shape
// accepts any array).
func wantEmpty(t *testing.T, what string, v any) {
	t.Helper()
	if a, ok := v.([]any); !ok || len(a) != 0 {
		t.Fatalf("%s = %v, want []", what, v)
	}
}

func wsGitStatus(c *ctClient, id string) map[string]any {
	c.t.Helper()
	st := c.get("/api/workspaces/" + esc(id) + "/git/status").Want(200).Obj()
	assertShape(c.t, "git status", st, gitStatusShape)
	return st
}

func branchNames(c *ctClient, id string) map[string]map[string]any {
	c.t.Helper()
	out := map[string]map[string]any{}
	bs, _ := c.get("/api/workspaces/" + esc(id) + "/git/branches").Want(200).Obj()["branches"].([]any)
	for _, b := range bs {
		m, _ := b.(map[string]any)
		out[str(m["name"])] = m
	}
	return out
}

func wsWantErr(t *testing.T, r *ctResp, status int, msg string) {
	t.Helper()
	r.Want(status)
	if got := str(r.Obj()["error"]); got != msg {
		t.Fatalf("%d error = %q, want %q", status, got, msg)
	}
}

func wantErrContains(t *testing.T, r *ctResp, status int, sub string) {
	t.Helper()
	r.Want(status)
	if got := str(r.Obj()["error"]); !strings.Contains(got, sub) {
		t.Fatalf("%d error = %q, want it to contain %q", status, got, sub)
	}
}

func TestCtWorkspacesCRUD(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	dir := ctTempDir(t)

	// route: POST /api/workspaces
	wsWantErr(t, c.post("/api/workspaces", map[string]any{"path": dir}), 400, "Path and name are required")
	wsWantErr(t, c.post("/api/workspaces", map[string]any{"name": "x"}), 400, "Path and name are required")
	wsWantErr(t, c.post("/api/workspaces", map[string]any{"path": dir, "name": "x", "remoteHostId": "ct-no-such-host"}), 400, "Unknown remote host")

	mark := ws.mark()
	name := uniq("ct-ws")
	w := c.post("/api/workspaces", map[string]any{"path": dir, "name": name}).Want(201).Obj()
	assertShape(t, "created workspace", w, workspaceShape)
	id := str(w["id"])
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(id)) })
	if w["path"] != dir || w["name"] != name || w["isTemporary"] != false || w["showInList"] != true || w["isWorktree"] != false {
		t.Fatalf("created workspace = %v", w)
	}
	ev := ws.waitFor(mark, 5*time.Second, "workspace_created", wsEvent("workspace_created", id))
	assertShape(t, "workspace_created", ev["data"], workspaceShape)

	dup := c.post("/api/workspaces", map[string]any{"path": dir, "name": "other"}).Want(409).Obj()
	if dup["error"] != "Workspace with this path already exists" || dig(dup, "workspace", "id") != id {
		t.Fatalf("duplicate path: %v", dup)
	}

	// route: GET /api/workspaces/:id
	g := c.get("/api/workspaces/" + esc(id)).Want(200).Obj()
	assertShape(t, "workspace", g, workspaceShape)
	if g["threadCount"] != float64(0) {
		t.Fatalf("threadCount = %v, want 0", g["threadCount"])
	}
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws"), 404, "Workspace not found")

	// route: GET /api/workspaces
	list := c.get("/api/workspaces").Want(200).Arr()
	var defaultID string
	found := false
	for _, x := range list {
		m, _ := x.(map[string]any)
		assertShape(t, "workspace list item", m, obj{"id": "string", "threadCount": "number", "isDefault": "bool"})
		if m["isDefault"] == true {
			defaultID = str(m["id"])
		}
		if m["id"] == id {
			found = true
			if m["isDefault"] != false {
				t.Fatalf("new workspace isDefault = %v", m["isDefault"])
			}
		}
	}
	if !found {
		t.Fatalf("workspace %s missing from list", id)
	}
	for _, q := range []string{"?includeHiddenTemporary=true", "?includeWorktrees=true", "?includeArchived=true"} {
		if !containsID(c.get("/api/workspaces"+q).Want(200).Arr(), id) {
			t.Fatalf("workspace missing from list%s", q)
		}
	}

	// route: PUT /api/workspaces/:id
	wsWantErr(t, c.put("/api/workspaces/"+esc(id), map[string]any{"name": "  "}), 400, "Project name cannot be empty")
	wsWantErr(t, c.put("/api/workspaces/"+esc(id), map[string]any{"icon": "data:image/gif;base64,R0lGOD=="}), 400, "Project icon must be an emoji or a small PNG")
	wsWantErr(t, c.put("/api/workspaces/ct-no-such-ws", map[string]any{"name": "x"}), 404, "Workspace not found")
	mark = ws.mark()
	u := c.put("/api/workspaces/"+esc(id), map[string]any{
		"name": "ct renamed", "icon": "🚀",
		// Not writable through this route: they have their own endpoints.
		"pinnedReferences": `[{"uri":"alma://project/x","label":"x"}]`, "projectCard": `{"brief":"x"}`, "projectConfig": `{}`,
		"additionalPaths": `["/tmp"]`,
	}).Want(200).Obj()
	assertShape(t, "updated workspace", u, workspaceShape)
	if u["name"] != "ct renamed" || u["icon"] != "🚀" || u["pinnedReferences"] != nil || u["projectCard"] != nil || u["projectConfig"] != nil || u["additionalPaths"] != nil {
		t.Fatalf("updated workspace = %v", u)
	}
	ws.waitFor(mark, 5*time.Second, "workspace_updated", wsEvent("workspace_updated", id))
	png := "data:image/png;base64,iVBORw0KGgo="
	if got := c.put("/api/workspaces/"+esc(id), map[string]any{"icon": png}).Want(200).Obj()["icon"]; got != png {
		t.Fatalf("png icon = %v", got)
	}
	if got := c.put("/api/workspaces/"+esc(id), map[string]any{"icon": strings.Repeat("a", 40)}).Want(200).Obj()["icon"]; got != strings.Repeat("a", 32) {
		t.Fatalf("long icon = %v, want it cut to 32 chars", got)
	}
	if got := c.put("/api/workspaces/"+esc(id), map[string]any{"icon": ""}).Want(200).Obj()["icon"]; got != nil {
		t.Fatalf("empty icon = %v, want null", got)
	}
	if g := c.get("/api/workspaces/" + esc(id)).Want(200).Obj(); g["name"] != "ct renamed" {
		t.Fatalf("rename not persisted: %v", g)
	}

	// route: DELETE /api/workspaces/:id
	if defaultID != "" {
		wsWantErr(t, c.del("/api/workspaces/"+esc(defaultID)), 400, "Cannot delete the default workspace")
	}
	wsWantErr(t, c.del("/api/workspaces/ct-no-such-ws"), 404, "Workspace not found")

	// A workspace with threads is archived, not deleted; adding its path
	// again restores it.
	dir2 := ctTempDir(t)
	w2 := ctWorkspace(t, c, dir2)
	id2 := str(w2["id"])
	ctThread(t, c, map[string]any{"workspaceId": id2})
	if n := c.get("/api/workspaces/" + esc(id2)).Want(200).Obj()["threadCount"]; n != float64(1) {
		t.Fatalf("threadCount = %v, want 1", n)
	}
	mark = ws.mark()
	if r := c.del("/api/workspaces/" + esc(id2)).Want(204); len(r.Body) != 0 {
		t.Fatalf("204 with body %q", r.Body)
	}
	ws.waitFor(mark, 5*time.Second, "workspace_deleted (archive)", wsEvent("workspace_deleted", id2))
	arch := c.get("/api/workspaces/" + esc(id2)).Want(200).Obj()
	if str(arch["archivedAt"]) == "" {
		t.Fatalf("workspace with threads not archived: %v", arch)
	}
	if containsID(c.get("/api/workspaces").Want(200).Arr(), id2) {
		t.Fatal("archived workspace still in the default list")
	}
	if !containsID(c.get("/api/workspaces?includeArchived=true").Want(200).Arr(), id2) {
		t.Fatal("archived workspace missing from includeArchived list")
	}
	mark = ws.mark()
	rest := c.post("/api/workspaces", map[string]any{"path": dir2, "name": "restored"}).Want(200).Obj()
	if rest["id"] != id2 || rest["archivedAt"] != nil {
		t.Fatalf("re-adding an archived path = %v", rest)
	}
	ws.waitFor(mark, 5*time.Second, "workspace_created (restore)", wsEvent("workspace_created", id2))

	// Without threads it is deleted.
	mark = ws.mark()
	c.del("/api/workspaces/" + esc(id)).Want(204)
	ws.waitFor(mark, 5*time.Second, "workspace_deleted", wsEvent("workspace_deleted", id))
	c.get("/api/workspaces/" + esc(id)).Want(404)
}

func TestCtWorkspacesFiles(t *testing.T) {
	c := newClient(t)
	root := ctTempDir(t)
	dir := filepath.Join(root, "proj")
	ctWriteFile(t, dir, "src/a.ts", "export const a = 1;\n")
	ctWriteFile(t, dir, "b.txt", "bee\n")
	ctWriteFile(t, dir, ".hidden", "h\n")
	ctWriteFile(t, dir, "Zdir/z.md", "# z\n")
	pngBytes := []byte("\x89PNG\r\n\x1a\nct-binary-payload")
	if err := os.WriteFile(filepath.Join(dir, "img.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	id := str(ctWorkspace(t, c, dir)["id"])
	p := "/api/workspaces/" + esc(id)

	// route: GET /api/workspaces/:id/files
	tree := c.get(p + "/files").Want(200).Obj()
	assertShape(t, "files", tree, obj{"files": "array", "workspacePath": "string"})
	if tree["workspacePath"] != dir {
		t.Fatalf("workspacePath = %v, want %s", tree["workspacePath"], dir)
	}
	files := tree["files"].([]any)
	var names []string
	for _, f := range files {
		names = append(names, str(dig(f, "name")))
	}
	// Directories first, then files, each by case-insensitive name; dotfiles hidden.
	if want := "src Zdir b.txt img.png"; strings.Join(names, " ") != want {
		t.Fatalf("top-level entries = %v, want %s", names, want)
	}
	assertShape(t, "dir entry", files[0], obj{"name": "src", "path": "src", "type": "directory", "children": arr{
		obj{"name": "a.ts", "path": "src/a.ts", "type": "file", "size": float64(20), "modifiedAt": "string"},
	}})
	hidden := c.get(p + "/files?showHiddenFiles=true").Want(200).Obj()["files"].([]any)
	if len(hidden) != len(files)+1 || dig(hidden, 2, "name") != ".hidden" {
		t.Fatalf("showHiddenFiles entries = %v", hidden)
	}
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/files"), 404, "Workspace not found")

	// route: GET /api/workspaces/:id/files/{*filePath}
	f := c.get(p + "/files/src/a.ts").Want(200).Obj()
	assertShape(t, "file", f, obj{"content": "export const a = 1;\n", "language": "string", "size": float64(20), "tooLarge": false, "truncated": false, "path": "src/a.ts"})
	wsWantErr(t, c.get(p+"/files/src"), 400, "Path is a directory")
	wsWantErr(t, c.get(p+"/files/nope.txt"), 404, "File not found")
	wsWantErr(t, c.get(p+"/files/..%2F..%2Fetc%2Fpasswd"), 403, "Access denied")

	// route: PUT /api/workspaces/:id/files/{*filePath}
	wsWantErr(t, c.put(p+"/files/b.txt", map[string]any{"content": 5}), 400, "content must be a string")
	wsWantErr(t, c.put(p+"/files/..%2Fescape.txt", map[string]any{"content": "x"}), 403, "Access denied")
	assertShape(t, "file write", c.put(p+"/files/b.txt", map[string]any{"content": "written\n"}).Want(200).Obj(), obj{"success": true, "bytes": float64(8)})
	if s, _ := ctReadFile(t, dir, "b.txt"); s != "written\n" {
		t.Fatalf("b.txt on disk = %q", s)
	}
	if got := c.get(p + "/files/b.txt").Want(200).Obj()["content"]; got != "written\n" {
		t.Fatalf("b.txt read back = %v", got)
	}

	// route: GET /api/workspaces/:id/files-binary/{*filePath}
	bin := c.get(p + "/files-binary/img.png").Want(200)
	if !bytes.Equal(bin.Body, pngBytes) || !strings.HasPrefix(bin.Header.Get("Content-Type"), "image/png") || bin.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("binary: type %q ranges %q body %q", bin.Header.Get("Content-Type"), bin.Header.Get("Accept-Ranges"), bin.Body)
	}
	c.hdr.Set("Range", "bytes=0-3")
	part := c.get(p + "/files-binary/img.png").Want(206)
	c.hdr.Del("Range")
	if !bytes.Equal(part.Body, pngBytes[:4]) || part.Header.Get("Content-Range") != "bytes 0-3/"+strconv.Itoa(len(pngBytes)) {
		t.Fatalf("range: %q content-range %q", part.Body, part.Header.Get("Content-Range"))
	}
	wsWantErr(t, c.get(p+"/files-binary/src"), 400, "Path is a directory")
	wsWantErr(t, c.get(p+"/files-binary/nope.png"), 404, "File not found")
	wsWantErr(t, c.get(p+"/files-binary/..%2F..%2Fetc%2Fpasswd"), 403, "Access denied")

	// route: POST /api/workspaces/:id/files/touch
	wsWantErr(t, c.post(p+"/files/touch", map[string]any{}), 400, "File path is required")
	wsWantErr(t, c.post(p+"/files/touch", map[string]any{"filePath": "../x.txt"}), 403, "Access denied")
	assertShape(t, "touch", c.post(p+"/files/touch", map[string]any{"filePath": "t.txt"}).Want(200).Obj(), obj{"created": true})
	assertShape(t, "touch again", c.post(p+"/files/touch", map[string]any{"filePath": "t.txt"}).Want(200).Obj(), obj{"created": false})
	if _, ok := ctReadFile(t, dir, "t.txt"); !ok {
		t.Fatal("touch did not create t.txt")
	}

	// route: POST /api/workspaces/:id/files-upload
	// Files dropped on the desktop's Files tree (Discord: starryard): the
	// raw body lands at ?path=, its folders made; unique=1 keeps a file
	// already there and answers "name 2.ext".
	up := func(rel, q string, data []byte) *ctResp {
		return c.post(p+"/files-upload?path="+url.QueryEscape(rel)+q, data)
	}
	wsWantErr(t, c.post(p+"/files-upload", []byte("x")), 400, "File path is required")
	wsWantErr(t, up("../evil.bin", "", []byte("x")), 403, "Access denied: path traversal detected")
	dropped := []byte("\x00\x01drop\xff")
	assertShape(t, "upload", up("up/deep/a.bin", "", dropped).Want(200).Obj(), obj{"success": true, "path": "up/deep/a.bin", "bytes": float64(len(dropped))})
	if got, _ := ctReadFile(t, dir, "up/deep/a.bin"); got != string(dropped) {
		t.Fatalf("uploaded bytes = %q", got)
	}
	assertShape(t, "upload unique", up("up/deep/a.bin", "&unique=1", []byte("2")).Want(200).Obj(), obj{"path": "up/deep/a 2.bin"})
	if got, _ := ctReadFile(t, dir, "up/deep/a.bin"); got != string(dropped) {
		t.Fatalf("unique upload overwrote a.bin: %q", got)
	}
	if got, _ := ctReadFile(t, dir, "up/deep/a 2.bin"); got != "2" {
		t.Fatalf("a 2.bin = %q", got)
	}

	// route: POST /api/workspaces/:id/files/mkdir
	wsWantErr(t, c.post(p+"/files/mkdir", map[string]any{}), 400, "Directory path is required")
	wsWantErr(t, c.post(p+"/files/mkdir", map[string]any{"dirPath": "../x"}), 403, "Access denied: path traversal detected")
	assertShape(t, "mkdir", c.post(p+"/files/mkdir", map[string]any{"dirPath": "d1/d2"}).Want(200).Obj(), obj{"success": true, "path": "d1/d2"})
	if st, err := os.Stat(filepath.Join(dir, "d1", "d2")); err != nil || !st.IsDir() {
		t.Fatalf("mkdir: %v", err)
	}
	// Containment is on a separator boundary: a sibling directory whose
	// name starts with the workspace's ("proj-evil" next to "proj") is
	// outside. 403, nothing created.
	wsWantErr(t, c.post(p+"/files/mkdir", map[string]any{"dirPath": "../proj-evil"}), 403, "Access denied: path traversal detected")
	if _, err := os.Stat(filepath.Join(root, "proj-evil")); err == nil {
		t.Fatalf("sibling-prefix mkdir created a directory outside the workspace")
	}
	// mkdir may name the workspace root itself (it exists: a no-op).
	c.post(p+"/files/mkdir", map[string]any{"dirPath": "."}).Want(200)

	// route: POST /api/workspaces/:id/files/rename
	wsWantErr(t, c.post(p+"/files/rename", map[string]any{"oldPath": "b.txt"}), 400, "Old path and new name are required")
	wsWantErr(t, c.post(p+"/files/rename", map[string]any{"oldPath": "nope.txt", "newName": "x.txt"}), 404, "File not found")
	rn := c.post(p+"/files/rename", map[string]any{"oldPath": "b.txt", "newName": "c.txt"}).Want(200).Obj()
	if rn["success"] != true || !strings.HasSuffix(str(rn["newPath"]), "c.txt") {
		t.Fatalf("rename = %v", rn)
	}
	if _, ok := ctReadFile(t, dir, "b.txt"); ok {
		t.Fatal("rename left b.txt")
	}
	if s, _ := ctReadFile(t, dir, "c.txt"); s != "written\n" {
		t.Fatalf("c.txt = %q", s)
	}

	// route: POST /api/workspaces/:id/files/copy
	wsWantErr(t, c.post(p+"/files/copy", map[string]any{"sourcePath": "c.txt"}), 400, "Source and destination paths are required")
	wsWantErr(t, c.post(p+"/files/copy", map[string]any{"sourcePath": "nope.txt", "destinationPath": "n2.txt"}), 404, "Source file not found")
	assertShape(t, "copy", c.post(p+"/files/copy", map[string]any{"sourcePath": "c.txt", "destinationPath": "c2.txt"}).Want(200).Obj(),
		obj{"success": true, "destinationPath": "c2.txt"})
	if s, _ := ctReadFile(t, dir, "c.txt"); s != "written\n" {
		t.Fatal("copy removed the source")
	}
	if s, _ := ctReadFile(t, dir, "c2.txt"); s != "written\n" {
		t.Fatalf("c2.txt = %q", s)
	}
	c.post(p+"/files/copy", map[string]any{"sourcePath": "src", "destinationPath": "src2"}).Want(200)
	if s, _ := ctReadFile(t, dir, "src2/a.ts"); s != "export const a = 1;\n" {
		t.Fatalf("directory copy: src2/a.ts = %q", s)
	}

	// route: POST /api/workspaces/:id/files/move
	wsWantErr(t, c.post(p+"/files/move", map[string]any{"destinationPath": "x"}), 400, "Source and destination paths are required")
	wsWantErr(t, c.post(p+"/files/move", map[string]any{"sourcePath": "nope.txt", "destinationPath": "n2.txt"}), 404, "Source file not found")
	assertShape(t, "move", c.post(p+"/files/move", map[string]any{"sourcePath": "c2.txt", "destinationPath": "d1/c2.txt"}).Want(200).Obj(),
		obj{"success": true, "destinationPath": "d1/c2.txt"})
	if _, ok := ctReadFile(t, dir, "c2.txt"); ok {
		t.Fatal("move left the source")
	}
	if s, _ := ctReadFile(t, dir, "d1/c2.txt"); s != "written\n" {
		t.Fatalf("moved file = %q", s)
	}

	// route: DELETE /api/workspaces/:id/files/{*filePath}
	assertShape(t, "delete dir", c.del(p+"/files/src2").Want(200).Obj(), obj{"success": true})
	if _, err := os.Stat(filepath.Join(dir, "src2")); !os.IsNotExist(err) {
		t.Fatalf("src2 still there: %v", err)
	}
	c.del(p + "/files/t.txt").Want(200)
	wsWantErr(t, c.del(p+"/files/t.txt"), 404, "File not found")
	c.get(p + "/files/t.txt").Want(404)
}

// Every file operation keeps to the workspace: "../proj-evil" (a sibling
// whose name extends the workspace's) is outside, and only mkdir may name
// the workspace root. Refused operations change nothing.
func TestCtWorkspacesFilesContainment(t *testing.T) {
	c := newClient(t)
	root := ctTempDir(t)
	dir := filepath.Join(root, "proj")
	evil := filepath.Join(root, "proj-evil")
	ctWriteFile(t, dir, "a.txt", "a\n")
	ctWriteFile(t, dir, "sub/s.txt", "s\n")
	ctWriteFile(t, evil, "e.txt", "e\n")
	id := str(ctWorkspace(t, c, dir)["id"])
	p := "/api/workspaces/" + esc(id)
	const denied = "Access denied: path traversal detected"

	// route: POST /api/workspaces/:id/files/rename
	wsWantErr(t, c.post(p+"/files/rename", map[string]any{"oldPath": "../proj-evil/e.txt", "newName": "x.txt"}), 403, denied)
	wsWantErr(t, c.post(p+"/files/rename", map[string]any{"oldPath": "a.txt", "newName": "../../proj-evil/a.txt"}), 403, denied)
	// The new name stays in the old entry's directory.
	wsWantErr(t, c.post(p+"/files/rename", map[string]any{"oldPath": "sub/s.txt", "newName": "../s.txt"}), 403, denied)
	wsWantErr(t, c.post(p+"/files/rename", map[string]any{"oldPath": ".", "newName": "x"}), 403, denied)
	// route: POST /api/workspaces/:id/files/copy
	wsWantErr(t, c.post(p+"/files/copy", map[string]any{"sourcePath": "../proj-evil/e.txt", "destinationPath": "e.txt"}), 403, denied)
	wsWantErr(t, c.post(p+"/files/copy", map[string]any{"sourcePath": "a.txt", "destinationPath": "../proj-evil/a.txt"}), 403, denied)
	wsWantErr(t, c.post(p+"/files/copy", map[string]any{"sourcePath": ".", "destinationPath": "copy"}), 403, denied)
	// route: POST /api/workspaces/:id/files/move
	wsWantErr(t, c.post(p+"/files/move", map[string]any{"sourcePath": "../proj-evil/e.txt", "destinationPath": "e.txt"}), 403, denied)
	wsWantErr(t, c.post(p+"/files/move", map[string]any{"sourcePath": "a.txt", "destinationPath": "../proj-evil/a.txt"}), 403, denied)
	wsWantErr(t, c.post(p+"/files/move", map[string]any{"sourcePath": "sub", "destinationPath": "."}), 403, denied)
	// route: DELETE /api/workspaces/:id/files/{*filePath}
	wsWantErr(t, c.del(p+"/files/..%2Fproj-evil%2Fe.txt"), 403, denied)
	wsWantErr(t, c.del(p+"/files/%2E"), 403, denied)

	if s, _ := ctReadFile(t, evil, "e.txt"); s != "e\n" {
		t.Fatalf("proj-evil/e.txt = %q", s)
	}
	for _, f := range []string{"a.txt", "proj-evil/a.txt", "e.txt", "s.txt", "copy"} {
		base := dir
		if strings.HasPrefix(f, "proj-evil/") {
			base, f = evil, strings.TrimPrefix(f, "proj-evil/")
		}
		_, ok := ctReadFile(t, base, f)
		if want := f == "a.txt" && base == dir; ok != want {
			t.Errorf("%s exists = %v after refused operations", filepath.Join(base, f), ok)
		}
	}
	if s, _ := ctReadFile(t, dir, "sub/s.txt"); s != "s\n" {
		t.Fatalf("sub/s.txt = %q", s)
	}
}

func TestCtWorkspacesPreview(t *testing.T) {
	c := newClient(t)
	dir := ctTempDir(t)
	ctWriteFile(t, dir, "index.html", "<h1>ct preview</h1>\n")
	ctWriteFile(t, dir, "pages/about.html", "<p>about</p>\n")
	id := str(ctWorkspace(t, c, dir)["id"])
	p := "/api/workspaces/" + esc(id)

	// route: GET /api/workspaces/:id/preview/detect
	assertShape(t, "detect", c.get(p+"/preview/detect").Want(200).Obj(), obj{"type": "static", "command": "", "defaultPort": "number"})
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/preview/detect"), 404, "Workspace not found")
	// route: GET /api/workspaces/:id/preview/html-files
	hf := c.get(p + "/preview/html-files").Want(200).Obj()
	assertShape(t, "html-files", hf, obj{"htmlFiles": arr{"string"}})
	if got := strings.Join(toStrings(hf["htmlFiles"]), ","); !strings.Contains(got, "index.html") || !strings.Contains(got, "about.html") {
		t.Fatalf("htmlFiles = %v", got)
	}
	// route: GET /api/workspaces/:id/preview/status
	assertShape(t, "status (stopped)", c.get(p+"/preview/status").Want(200).Obj(), obj{"status": "stopped"})
	// route: POST /api/workspaces/:id/preview/stop
	wsWantErr(t, c.post(p+"/preview/stop", map[string]any{}), 404, "No preview server running for this workspace")

	// route: WS /ws/preview/:rest
	pws := wsDial(t, "/ws/preview/"+id)
	mark := pws.mark()
	// route: POST /api/workspaces/:id/preview/start
	wsWantErr(t, c.post("/api/workspaces/ct-no-such-ws/preview/start", map[string]any{"staticOnly": true, "entryFile": "index.html"}), 404, "Workspace not found")
	info := c.post(p+"/preview/start", map[string]any{"staticOnly": true, "entryFile": "index.html"}).Want(200).Obj()
	t.Cleanup(func() { c.post(p+"/preview/stop", map[string]any{}) })
	assertShape(t, "preview info", info, obj{
		"workspaceId": id, "workspacePath": dir, "port": "number", "url": "string", "projectType": "string",
		"command": "string", "status": "string",
	})
	ctEventually(t, "preview running", func() bool {
		return c.get(p + "/preview/status").Want(200).Obj()["status"] == "running"
	})
	st := c.get(p + "/preview/status").Want(200).Obj()
	if st["url"] != info["url"] || st["workspaceId"] != id {
		t.Fatalf("status = %v", st)
	}
	resp, err := http.Get(str(info["url"]))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "ct preview") {
		t.Fatalf("GET %s = %d %q", info["url"], resp.StatusCode, body)
	}
	ev := pws.waitFor(mark, 5*time.Second, "preview_status", isType("preview_status"))
	assertShape(t, "preview_status", ev, obj{"type": "preview_status", "workspaceId": id, "status": "string", "url": "string"})
	// A late subscriber gets the current status on connect.
	pws2 := wsDial(t, "/ws/preview/"+id)
	pws2.waitFor(0, 5*time.Second, "preview_status on connect", isType("preview_status"))

	mark = pws.mark()
	assertShape(t, "stop", c.post(p+"/preview/stop", map[string]any{}).Want(200).Obj(), obj{"success": true})
	assertShape(t, "status after stop", c.get(p+"/preview/status").Want(200).Obj(), obj{"status": "stopped"})
	wsWantErr(t, c.post(p+"/preview/stop", map[string]any{}), 404, "No preview server running for this workspace")
	wsWantErr(t, c.post("/api/workspaces/ct-no-such-ws/preview/stop", map[string]any{}), 404, "Workspace not found")

	// An empty folder has no project type: start fails and the status
	// channel reports the error.
	empty := ctTempDir(t)
	eid := str(ctWorkspace(t, c, empty)["id"])
	assertShape(t, "detect empty", c.get("/api/workspaces/"+esc(eid)+"/preview/detect").Want(200).Obj(), obj{"type": "unknown"})
	wantEmpty(t, "html-files empty", c.get("/api/workspaces/" + esc(eid) + "/preview/html-files").Want(200).Obj()["htmlFiles"])
	ews := wsDial(t, "/ws/preview/"+eid)
	emark := ews.mark()
	r := c.post("/api/workspaces/"+esc(eid)+"/preview/start", map[string]any{})
	t.Cleanup(func() { c.post("/api/workspaces/"+esc(eid)+"/preview/stop", map[string]any{}) })
	wsWantErr(t, r, 500, "Could not detect project type. Ensure you have a package.json with dependencies installed, or an index.html file.")
	ews.waitFor(emark, 5*time.Second, "preview_status error", func(m map[string]any) bool {
		return m["type"] == "preview_status" && m["status"] == "error"
	})
}

func toStrings(v any) []string {
	a, _ := v.([]any)
	out := make([]string, 0, len(a))
	for _, x := range a {
		out = append(out, str(x))
	}
	return out
}

func TestCtWorkspacesGitBasics(t *testing.T) {
	c := newClient(t)

	// A plain folder becomes a repository through init.
	plain := ctTempDir(t)
	pid := str(ctWorkspace(t, c, plain)["id"])
	pp := "/api/workspaces/" + esc(pid)
	// route: GET /api/workspaces/:id/git/is-repo
	assertShape(t, "is-repo (plain)", c.get(pp+"/git/is-repo").Want(200).Obj(), obj{"isGitRepo": false})
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/git/is-repo"), 404, "Workspace not found")
	// route: GET /api/workspaces/:id/git/status
	if st := c.get(pp + "/git/status").Want(200).Obj(); st["isGitRepo"] != false {
		t.Fatalf("status of a plain folder = %v", st)
	}
	// route: POST /api/workspaces/:id/git/init
	assertShape(t, "init", c.post(pp+"/git/init", map[string]any{}).Want(200).Obj(), obj{"success": true})
	assertShape(t, "is-repo (after init)", c.get(pp+"/git/is-repo").Want(200).Obj(), obj{"isGitRepo": true})
	if gi, ok := ctReadFile(t, plain, ".gitignore"); !ok || !strings.HasPrefix(gi, "# Alma") {
		t.Fatalf(".gitignore after init = %q (exists %v)", gi, ok)
	}
	if _, err := os.Stat(filepath.Join(plain, ".git")); err != nil {
		t.Fatalf("init made no .git: %v", err)
	}

	repo := ctGitRepo(t)
	id := str(ctWorkspace(t, c, repo)["id"])
	p := "/api/workspaces/" + esc(id)
	st := wsGitStatus(c, id)
	if st["isGitRepo"] != true || st["branch"] != "main" || st["upstream"] != nil || len(st["unstaged"].([]any)) != 0 {
		t.Fatalf("clean status = %v", st)
	}
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/git/status"), 404, "Workspace not found")

	ctWriteFile(t, repo, "README.md", "# ct\nchanged\n")
	ctWriteFile(t, repo, "a.txt", "alpha\n")
	st = wsGitStatus(c, id)
	if e := gitEntry(st["unstaged"], "README.md"); e == nil || e["status"] != "modified" || e["staged"] != false {
		t.Fatalf("README.md entry = %v (status %v)", e, st)
	}
	if e := gitEntry(st["unstaged"], "a.txt"); e == nil || e["status"] != "untracked" {
		t.Fatalf("a.txt entry = %v", e)
	}

	// route: GET /api/workspaces/:id/git/diff
	d := c.get(p + "/git/diff?path=README.md").Want(200).Obj()
	if !strings.Contains(str(d["diff"]), "+changed") {
		t.Fatalf("diff = %v", d)
	}
	if d := str(c.get(p + "/git/diff?path=a.txt").Want(200).Obj()["diff"]); !strings.Contains(d, "new file mode") || !strings.Contains(d, "+alpha") {
		t.Fatalf("untracked diff = %q", d)
	}
	// route: GET /api/workspaces/:id/git/diff-stats
	assertShape(t, "diff-stats", c.get(p+"/git/diff-stats").Want(200).Obj(), obj{"additions": "number", "deletions": "number", "filesChanged": "number"})

	// route: POST /api/workspaces/:id/git/stage
	wsWantErr(t, c.post(p+"/git/stage", map[string]any{}), 400, "paths array is required")
	assertShape(t, "stage", c.post(p+"/git/stage", map[string]any{"paths": []string{"a.txt"}}).Want(200).Obj(), obj{"success": true})
	st = wsGitStatus(c, id)
	if e := gitEntry(st["staged"], "a.txt"); e == nil || e["status"] != "added" || e["staged"] != true {
		t.Fatalf("staged a.txt = %v", st)
	}
	if d := str(c.get(p + "/git/diff?path=a.txt&staged=true").Want(200).Obj()["diff"]); !strings.Contains(d, "+alpha") {
		t.Fatalf("staged diff = %q", d)
	}
	// route: POST /api/workspaces/:id/git/unstage
	wsWantErr(t, c.post(p+"/git/unstage", map[string]any{"paths": "a.txt"}), 400, "paths array is required")
	c.post(p+"/git/unstage", map[string]any{"paths": []string{"a.txt"}}).Want(200)
	if st = wsGitStatus(c, id); gitEntry(st["staged"], "a.txt") != nil || gitEntry(st["unstaged"], "a.txt") == nil {
		t.Fatalf("after unstage: %v", st)
	}
	// route: POST /api/workspaces/:id/git/stage-all
	assertShape(t, "stage-all", c.post(p+"/git/stage-all", map[string]any{}).Want(200).Obj(), obj{"success": true})
	if st = wsGitStatus(c, id); len(st["staged"].([]any)) != 2 || len(st["unstaged"].([]any)) != 0 {
		t.Fatalf("after stage-all: %v", st)
	}
	// route: POST /api/workspaces/:id/git/unstage-all
	assertShape(t, "unstage-all", c.post(p+"/git/unstage-all", map[string]any{}).Want(200).Obj(), obj{"success": true})
	if st = wsGitStatus(c, id); len(st["staged"].([]any)) != 0 {
		t.Fatalf("after unstage-all: %v", st)
	}
	// route: POST /api/workspaces/:id/git/discard
	wsWantErr(t, c.post(p+"/git/discard", map[string]any{}), 400, "paths array is required")
	c.post(p+"/git/discard", map[string]any{"paths": []string{"README.md"}}).Want(200)
	if s, _ := ctReadFile(t, repo, "README.md"); s != "# ct\n" {
		t.Fatalf("README.md after discard = %q", s)
	}

	// route: POST /api/workspaces/:id/git/commit
	wsWantErr(t, c.post(p+"/git/commit", map[string]any{}), 400, "Commit message is required")
	// Nothing staged: git explains it on stdout only, and that is the message.
	wantErrContains(t, c.post(p+"/git/commit", map[string]any{"message": "nothing"}), 500, "to commit")
	c.post(p+"/git/stage", map[string]any{"paths": []string{"a.txt"}}).Want(200)
	cm := c.post(p+"/git/commit", map[string]any{"message": "add a"}).Want(200).Obj()
	assertShape(t, "commit", cm, gitCommitShape)
	if cm["message"] != "add a" || cm["author"] != "CT" || len(cm["parentHashes"].([]any)) != 1 {
		t.Fatalf("commit = %v", cm)
	}
	if head := ctGit(t, repo, "rev-parse", "HEAD"); head != cm["hash"] {
		t.Fatalf("HEAD %s, commit hash %v", head, cm["hash"])
	}

	// route: GET /api/workspaces/:id/git/log
	lg := c.get(p + "/git/log").Want(200).Obj()
	assertShape(t, "log", lg, obj{"commits": arr{gitCommitShape}})
	if n := len(lg["commits"].([]any)); n != 2 || dig(lg, "commits", 0, "message") != "add a" || dig(lg, "commits", 1, "message") != "initial" {
		t.Fatalf("log = %v", lg)
	}
	if lg := c.get(p + "/git/log?limit=1").Want(200).Obj(); len(lg["commits"].([]any)) != 1 {
		t.Fatalf("log?limit=1 = %v", lg)
	}
	if lg := c.get(p + "/git/log?limit=1&skip=1").Want(200).Obj(); dig(lg, "commits", 0, "message") != "initial" {
		t.Fatalf("log?skip=1 = %v", lg)
	}

	// route: GET /api/workspaces/:id/git/commit/:hash
	det := c.get(p + "/git/commit/" + str(cm["hash"])).Want(200).Obj()
	assertShape(t, "commit detail", det, obj{
		"hash": cm["hash"], "shortHash": "string", "message": "add a", "body": "string", "author": "CT",
		"authorEmail": "ct@example.invalid", "date": "string", "parentHashes": arr{"string"}, "diff": "string",
		"stats": obj{"filesChanged": float64(1), "additions": float64(1), "deletions": float64(0)},
	})
	if !strings.Contains(str(det["diff"]), "a.txt") {
		t.Fatalf("commit diff = %v", det["diff"])
	}
	wantErrContains(t, c.get(p+"/git/commit/deadbeef"), 500, "Failed to get commit detail")

	// route: GET /api/workspaces/:id/git/branches
	bs := c.get(p + "/git/branches").Want(200).Obj()
	assertShape(t, "branches", bs, obj{"branches": arr{obj{"name": "string", "current": "bool", "remote": "bool"}}})
	if b := branchNames(c, id)["main"]; b == nil || b["current"] != true || b["remote"] != false {
		t.Fatalf("branches = %v", bs)
	}

	// route: POST /api/workspaces/:id/git/create-branch
	wsWantErr(t, c.post(p+"/git/create-branch", map[string]any{}), 400, "Branch name is required")
	c.post(p+"/git/create-branch", map[string]any{"name": "feat"}).Want(200)
	if b := branchNames(c, id); b["feat"] == nil || b["feat"]["current"] != true {
		t.Fatalf("create-branch (checkout) = %v", b)
	}
	c.post(p+"/git/create-branch", map[string]any{"name": "feat2", "checkout": false}).Want(200)
	if b := branchNames(c, id); b["feat2"] == nil || b["feat2"]["current"] != false || b["feat"]["current"] != true {
		t.Fatalf("create-branch (no checkout) = %v", b)
	}

	// route: POST /api/workspaces/:id/git/checkout
	wsWantErr(t, c.post(p+"/git/checkout", map[string]any{}), 400, "Branch name is required")
	wantErrContains(t, c.post(p+"/git/checkout", map[string]any{"branch": "ct-nope"}), 500, "pathspec 'ct-nope'")
	c.post(p+"/git/checkout", map[string]any{"branch": "main"}).Want(200)
	if wsGitStatus(c, id)["branch"] != "main" {
		t.Fatal("checkout main did not switch")
	}

	// An unmerged branch needs force to delete.
	c.post(p+"/git/create-branch", map[string]any{"name": "unmerged"}).Want(200)
	ctWriteFile(t, repo, "u.txt", "u\n")
	c.post(p+"/git/stage-all", map[string]any{}).Want(200)
	c.post(p+"/git/commit", map[string]any{"message": "unmerged work"}).Want(200)
	c.post(p+"/git/checkout", map[string]any{"branch": "main"}).Want(200)

	// route: DELETE /api/workspaces/:id/git/branch
	wsWantErr(t, c.delBody(p+"/git/branch", map[string]any{}), 400, "Branch name is required")
	wantErrContains(t, c.delBody(p+"/git/branch", map[string]any{"name": "unmerged"}), 500, "not fully merged")
	c.delBody(p+"/git/branch", map[string]any{"name": "unmerged", "force": true}).Want(200)
	c.delBody(p+"/git/branch", map[string]any{"name": "feat2"}).Want(200)
	if b := branchNames(c, id); b["unmerged"] != nil || b["feat2"] != nil || b["feat"] == nil {
		t.Fatalf("branches after delete = %v", b)
	}
}

func TestCtWorkspacesGitRemoteStash(t *testing.T) {
	c := newClient(t)
	root := ctTempDir(t)
	bare := filepath.Join(root, "origin.git")
	ctGit(t, root, "init", "-q", "--bare", "-b", "main", bare)
	repo := ctGitRepo(t)
	ctGit(t, repo, "config", "pull.rebase", "false")
	ctGit(t, repo, "remote", "add", "origin", bare)
	ctGit(t, repo, "push", "-q", "-u", "origin", "main")
	id := str(ctWorkspace(t, c, repo)["id"])
	p := "/api/workspaces/" + esc(id)

	// route: GET /api/workspaces/:id/git/remotes
	rm := c.get(p + "/git/remotes").Want(200).Obj()
	assertShape(t, "remotes", rm, obj{"remotes": arr{obj{"name": "origin", "fetchUrl": bare, "pushUrl": bare}}})
	if len(rm["remotes"].([]any)) != 1 {
		t.Fatalf("remotes = %v", rm)
	}
	if st := wsGitStatus(c, id); st["upstream"] != "origin/main" || st["ahead"] != float64(0) || st["behind"] != float64(0) {
		t.Fatalf("tracking status = %v", st)
	}
	if b := branchNames(c, id); b["origin/main"] == nil || b["origin/main"]["remote"] != true || b["main"]["remote"] != false || b["main"]["upstream"] != "origin/main" {
		t.Fatalf("branches with remote = %v", b)
	}

	// Someone else pushes a commit.
	other := filepath.Join(root, "other")
	ctGit(t, root, "clone", "-q", bare, other)
	ctGit(t, other, "config", "user.name", "CT")
	ctGit(t, other, "config", "user.email", "ct@example.invalid")
	ctWriteFile(t, other, "remote.txt", "from remote\n")
	ctGit(t, other, "add", "remote.txt")
	ctGit(t, other, "commit", "-q", "-m", "remote change")
	ctGit(t, other, "push", "-q", "origin", "main")

	// route: POST /api/workspaces/:id/git/fetch
	assertShape(t, "fetch", c.post(p+"/git/fetch", map[string]any{"remote": "origin", "prune": true}).Want(200).Obj(), obj{"success": true})
	if st := wsGitStatus(c, id); st["behind"] != float64(1) {
		t.Fatalf("after fetch behind = %v", st["behind"])
	}
	wantErrContains(t, c.post(p+"/git/fetch", map[string]any{"remote": "ct-nope"}), 500, "ct-nope")

	// route: POST /api/workspaces/:id/git/pull
	assertShape(t, "pull", c.post(p+"/git/pull", map[string]any{"remote": "origin", "branch": "main"}).Want(200).Obj(), obj{"success": true})
	if s, _ := ctReadFile(t, repo, "remote.txt"); s != "from remote\n" {
		t.Fatalf("pull did not bring remote.txt (%q)", s)
	}
	if st := wsGitStatus(c, id); st["behind"] != float64(0) {
		t.Fatalf("after pull behind = %v", st["behind"])
	}

	// route: POST /api/workspaces/:id/git/push
	ctWriteFile(t, repo, "local.txt", "local\n")
	c.post(p+"/git/stage-all", map[string]any{}).Want(200)
	c.post(p+"/git/commit", map[string]any{"message": "local change"}).Want(200)
	if st := wsGitStatus(c, id); st["ahead"] != float64(1) {
		t.Fatalf("ahead = %v", st["ahead"])
	}
	assertShape(t, "push", c.post(p+"/git/push", map[string]any{"remote": "origin", "branch": "main"}).Want(200).Obj(), obj{"success": true})
	if s := ctGit(t, bare, "log", "-1", "--format=%s", "main"); s != "local change" {
		t.Fatalf("remote head = %q", s)
	}
	c.post(p+"/git/create-branch", map[string]any{"name": "topic"}).Want(200)
	c.post(p+"/git/push", map[string]any{"remote": "origin", "branch": "topic", "setUpstream": true}).Want(200)
	if b := branchNames(c, id)["topic"]; b == nil || b["upstream"] != "origin/topic" {
		t.Fatalf("topic after push -u = %v", b)
	}
	wantErrContains(t, c.post(p+"/git/push", map[string]any{"remote": "ct-nope", "branch": "topic"}), 500, "ct-nope")
	c.post(p+"/git/checkout", map[string]any{"branch": "main"}).Want(200)

	// route: GET /api/workspaces/:id/git/stash
	wantEmpty(t, "stash (empty)", c.get(p + "/git/stash").Want(200).Obj()["stashes"])
	// route: POST /api/workspaces/:id/git/stash/pop
	wsWantErr(t, c.post(p+"/git/stash/pop", map[string]any{}), 500, "No stash entries found.")

	// route: POST /api/workspaces/:id/git/stash/push
	ctWriteFile(t, repo, "README.md", "# ct\nstashed\n")
	assertShape(t, "stash push", c.post(p+"/git/stash/push", map[string]any{"message": "ct stash"}).Want(200).Obj(), obj{"success": true})
	if s, _ := ctReadFile(t, repo, "README.md"); s != "# ct\n" {
		t.Fatalf("README.md after stash push = %q", s)
	}
	sl := c.get(p + "/git/stash").Want(200).Obj()
	assertShape(t, "stash list", sl, obj{"stashes": arr{obj{"index": "number", "message": "string", "date": "string"}}})
	if len(sl["stashes"].([]any)) != 1 || !strings.Contains(str(dig(sl, "stashes", 0, "message")), "ct stash") || dig(sl, "stashes", 0, "index") != float64(0) {
		t.Fatalf("stash list = %v", sl)
	}
	// route: POST /api/workspaces/:id/git/stash/apply
	assertShape(t, "stash apply", c.post(p+"/git/stash/apply", map[string]any{"index": 0}).Want(200).Obj(), obj{"success": true})
	if s, _ := ctReadFile(t, repo, "README.md"); s != "# ct\nstashed\n" {
		t.Fatalf("README.md after apply = %q", s)
	}
	if n := len(c.get(p + "/git/stash").Want(200).Obj()["stashes"].([]any)); n != 1 {
		t.Fatalf("apply dropped the stash (%d left)", n)
	}
	c.post(p+"/git/discard", map[string]any{"paths": []string{"README.md"}}).Want(200)
	c.post(p+"/git/stash/pop", map[string]any{"index": 0}).Want(200)
	if s, _ := ctReadFile(t, repo, "README.md"); s != "# ct\nstashed\n" {
		t.Fatalf("README.md after pop = %q", s)
	}
	if n := len(c.get(p + "/git/stash").Want(200).Obj()["stashes"].([]any)); n != 0 {
		t.Fatalf("pop left %d stashes", n)
	}
	// route: POST /api/workspaces/:id/git/stash/drop
	c.post(p+"/git/stash/push", map[string]any{}).Want(200)
	assertShape(t, "stash drop", c.post(p+"/git/stash/drop", map[string]any{"index": 0}).Want(200).Obj(), obj{"success": true})
	if n := len(c.get(p + "/git/stash").Want(200).Obj()["stashes"].([]any)); n != 0 {
		t.Fatalf("drop left %d stashes", n)
	}
	if s, _ := ctReadFile(t, repo, "README.md"); s != "# ct\n" {
		t.Fatalf("drop restored the change: %q", s)
	}
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/git/stash"), 404, "Workspace not found")
}

// ctConflictRepo makes a repo where branch feature and main both change
// each file in files differently; HEAD is feature. core.editor is set so a
// rebase --continue never opens an editor.
func ctConflictRepo(t *testing.T, files ...string) string {
	t.Helper()
	repo := ctGitRepo(t)
	ctGit(t, repo, "config", "core.editor", "true")
	ctGit(t, repo, "checkout", "-q", "-b", "feature")
	for _, f := range files {
		ctWriteFile(t, repo, f, "feature side\n")
	}
	ctGit(t, repo, "add", "-A")
	ctGit(t, repo, "commit", "-q", "-m", "feature work")
	ctGit(t, repo, "checkout", "-q", "main")
	for _, f := range files {
		ctWriteFile(t, repo, f, "main side\n")
	}
	ctGit(t, repo, "add", "-A")
	ctGit(t, repo, "commit", "-q", "-m", "main work")
	ctGit(t, repo, "checkout", "-q", "feature")
	return repo
}

func bodyHas(s string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool { return r.IsGeneration() && bytes.Contains(r.Body, []byte(s)) }
}

func TestCtWorkspacesGitRebaseConflicts(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": model}})

	repo := ctConflictRepo(t, "conflict.txt")
	id := str(ctWorkspace(t, c, repo)["id"])
	p := "/api/workspaces/" + esc(id)

	// route: GET /api/workspaces/:id/git/rebase/status
	assertShape(t, "rebase status (idle)", c.get(p+"/git/rebase/status").Want(200).Obj(), obj{"inProgress": false, "progress": "null"})
	// route: GET /api/workspaces/:id/git/conflicts
	wantEmpty(t, "conflicts (none)", c.get(p + "/git/conflicts").Want(200).Obj()["conflicts"])
	// route: POST /api/workspaces/:id/git/conflicts/resolve-all-ai
	assertShape(t, "resolve-all-ai (none)", c.post(p+"/git/conflicts/resolve-all-ai", map[string]any{}).Want(200).Obj(),
		obj{"results": arr{}, "message": "No conflicts to resolve"})

	// route: POST /api/workspaces/:id/git/rebase
	// Without onto and without a remote it rebases onto origin/main, which
	// does not exist: a 200 that reports git's error.
	nr := c.post(p+"/git/rebase", map[string]any{}).Want(200).Obj()
	if nr["success"] != false || nr["hasConflicts"] != false || str(nr["error"]) == "" {
		t.Fatalf("rebase onto missing origin/main = %v", nr)
	}
	rb := c.post(p+"/git/rebase", map[string]any{"onto": "main"}).Want(200).Obj()
	assertShape(t, "rebase (conflict)", rb, obj{"success": false, "hasConflicts": true})
	rs := c.get(p + "/git/rebase/status").Want(200).Obj()
	assertShape(t, "rebase status (stopped)", rs, obj{"inProgress": true, "progress": obj{"current": "number", "total": "number"}})
	if st := wsGitStatus(c, id); gitEntry(st["conflicted"], "conflict.txt") == nil {
		t.Fatalf("conflicted = %v", st["conflicted"])
	}
	cf := c.get(p + "/git/conflicts").Want(200).Obj()
	assertShape(t, "conflicts", cf, obj{"conflicts": arr{obj{
		"path": "conflict.txt", "oursContent": "string", "theirsContent": "string", "baseContent?": "string|null", "conflictMarkers": "string",
	}}})
	if m := str(dig(cf, "conflicts", 0, "conflictMarkers")); !strings.Contains(m, "<<<<<<<") || !strings.Contains(m, "feature side") || !strings.Contains(m, "main side") {
		t.Fatalf("conflictMarkers = %q", m)
	}

	// route: POST /api/workspaces/:id/git/conflicts/resolve-ai
	wsWantErr(t, c.post(p+"/git/conflicts/resolve-ai", map[string]any{"filePath": "nope.txt"}), 404, "Conflict not found for the specified file")
	llm.On(bodyHas("Resolve this merge conflict in file: conflict.txt"), mockllm.Reply{Text: "merged side\n---EXPLANATION---\nKept both intents.\nCONFIDENCE: HIGH"})
	ra := c.post(p+"/git/conflicts/resolve-ai", map[string]any{"filePath": "conflict.txt", "context": map[string]any{"prTitle": "ct pr"}}).Want(200).Obj()
	assertShape(t, "resolve-ai", ra, obj{"filePath": "conflict.txt", "resolvedContent": "merged side", "explanation": "Kept both intents.", "confidence": "high"})
	if s, _ := ctReadFile(t, repo, "conflict.txt"); s != "merged side" {
		t.Fatalf("conflict.txt after resolve-ai = %q", s)
	}
	if st := wsGitStatus(c, id); len(st["conflicted"].([]any)) != 0 {
		t.Fatalf("still conflicted after resolve-ai: %v", st["conflicted"])
	}
	if _, ok := llm.WaitFor(time.Second, bodyHas("Resolve this merge conflict in file: conflict.txt")); !ok {
		t.Fatal("resolve-ai did not send the conflict to the tool model")
	}

	// route: POST /api/workspaces/:id/git/rebase/continue
	cont := c.post(p+"/git/rebase/continue", map[string]any{}).Want(200).Obj()
	assertShape(t, "rebase continue", cont, obj{"success": true, "hasMoreConflicts": false})
	assertShape(t, "rebase status (done)", c.get(p+"/git/rebase/status").Want(200).Obj(), obj{"inProgress": false})
	if s := ctGit(t, repo, "log", "--format=%s", "-2"); s != "feature work\nmain work" {
		t.Fatalf("history after rebase = %q", s)
	}
	// route: POST /api/workspaces/:id/git/rebase/abort
	// git's own message: "fatal: no rebase in progress" (newer git, mac1/mac2)
	// or "fatal: No rebase in progress?" (older git, Ubuntu 24.04).
	if r := c.post(p+"/git/rebase/abort", map[string]any{}).Want(500); !strings.EqualFold(strings.TrimSuffix(str(r.Obj()["error"]), "?"), "fatal: no rebase in progress") {
		t.Fatalf("rebase abort error = %q, want git's no-rebase message", str(r.Obj()["error"]))
	}

	// Second repo: two conflicts, one resolved by AI, one failing, one by
	// hand, then the rebase is aborted.
	repo2 := ctConflictRepo(t, "a.txt", "b.txt")
	id2 := str(ctWorkspace(t, c, repo2)["id"])
	p2 := "/api/workspaces/" + esc(id2)
	c.post(p2+"/git/rebase", map[string]any{"onto": "main"}).Want(200)
	if n := len(c.get(p2 + "/git/conflicts").Want(200).Obj()["conflicts"].([]any)); n != 2 {
		t.Fatalf("conflicts = %d, want 2", n)
	}
	llm.On(bodyHas("Resolve this merge conflict in file: b.txt"), mockllm.Reply{Status: 400, ErrorMessage: "ct refused"})
	llm.On(bodyHas("Resolve this merge conflict in file: a.txt"), mockllm.Reply{Text: "a merged\n---EXPLANATION---\nok\nCONFIDENCE: MEDIUM"})
	all := c.post(p2+"/git/conflicts/resolve-all-ai", map[string]any{}).Want(200).Obj()
	assertShape(t, "resolve-all-ai", all, obj{"results": arr{obj{"filePath": "string", "resolvedContent": "string", "explanation": "string", "confidence": "string"}}})
	byPath := map[string]map[string]any{}
	for _, r := range all["results"].([]any) {
		byPath[str(dig(r, "filePath"))] = r.(map[string]any)
	}
	if a := byPath["a.txt"]; a == nil || a["confidence"] != "medium" || a["resolvedContent"] != "a merged" {
		t.Fatalf("a.txt result = %v", a)
	}
	if b := byPath["b.txt"]; b == nil || b["confidence"] != "low" || !strings.HasPrefix(str(b["explanation"]), "Failed to resolve:") || !strings.Contains(str(b["resolvedContent"]), "<<<<<<<") {
		t.Fatalf("b.txt result = %v", b)
	}
	if s, _ := ctReadFile(t, repo2, "a.txt"); s != "a merged" {
		t.Fatalf("a.txt = %q", s)
	}
	if s, _ := ctReadFile(t, repo2, "b.txt"); !strings.Contains(s, "<<<<<<<") {
		t.Fatalf("a failed AI resolution was applied: b.txt = %q", s)
	}

	// route: POST /api/workspaces/:id/git/conflicts/resolve
	wsWantErr(t, c.post(p2+"/git/conflicts/resolve", map[string]any{"filePath": "b.txt"}), 400, "filePath and content are required")
	assertShape(t, "resolve", c.post(p2+"/git/conflicts/resolve", map[string]any{"filePath": "b.txt", "content": "by hand\n"}).Want(200).Obj(), obj{"success": true})
	if s, _ := ctReadFile(t, repo2, "b.txt"); s != "by hand\n" {
		t.Fatalf("b.txt = %q", s)
	}
	if st := wsGitStatus(c, id2); len(st["conflicted"].([]any)) != 0 {
		t.Fatalf("still conflicted: %v", st["conflicted"])
	}
	// A path outside the repository (lexically, through a symlink, or the
	// root itself) is refused before anything is written.
	wsWantErr(t, c.post(p2+"/git/conflicts/resolve", map[string]any{"filePath": "b.txt", "content": 1}), 400, "filePath and content are required")
	wsWantErr(t, c.post(p2+"/git/conflicts/resolve", map[string]any{"filePath": 1, "content": "x"}), 400, "filePath and content are required")
	wsWantErr(t, c.post(p2+"/git/conflicts/resolve", map[string]any{"filePath": "../ct-outside.txt", "content": "escaped\n"}), 403, "Access denied: path traversal detected")
	if _, ok := ctReadFile(t, filepath.Dir(repo2), "ct-outside.txt"); ok {
		t.Fatalf("resolve wrote outside the repository")
	}
	outDir := ctTempDir(t)
	if err := os.Symlink(outDir, filepath.Join(repo2, "ct-link")); err != nil {
		t.Fatal(err)
	}
	wsWantErr(t, c.post(p2+"/git/conflicts/resolve", map[string]any{"filePath": "ct-link/x.txt", "content": "escaped\n"}), 403, "Access denied: path traversal detected")
	if _, ok := ctReadFile(t, outDir, "x.txt"); ok {
		t.Fatalf("resolve wrote through a symlink out of the repository")
	}
	wsWantErr(t, c.post(p2+"/git/conflicts/resolve", map[string]any{"filePath": ".", "content": "x"}), 403, "Access denied: path traversal detected")
	os.Remove(filepath.Join(repo2, "ct-link"))

	assertShape(t, "rebase abort", c.post(p2+"/git/rebase/abort", map[string]any{}).Want(200).Obj(), obj{"success": true})
	assertShape(t, "rebase status (aborted)", c.get(p2+"/git/rebase/status").Want(200).Obj(), obj{"inProgress": false})
	if s, _ := ctReadFile(t, repo2, "a.txt"); s != "feature side\n" {
		t.Fatalf("a.txt after abort = %q", s)
	}
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/git/conflicts"), 404, "Workspace not found")
	wsWantErr(t, c.post("/api/workspaces/ct-no-such-ws/git/rebase", map[string]any{"onto": "main"}), 404, "Workspace not found")
}

func TestCtWorkspacesGitCommitMessage(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	repo := ctGitRepo(t)
	id := str(ctWorkspace(t, c, repo)["id"])
	p := "/api/workspaces/" + esc(id)

	// route: POST /api/workspaces/:id/git/generate-commit-message
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": "bogus"}})
	wsWantErr(t, c.post(p+"/git/generate-commit-message", map[string]any{}), 400, "Invalid tool model format")
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": "ct-no-such-provider:m"}})
	wsWantErr(t, c.post(p+"/git/generate-commit-message", map[string]any{}), 400, "Tool model provider not found, disabled, or not authenticated")
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": model}})
	wsWantErr(t, c.post(p+"/git/generate-commit-message", map[string]any{}), 400, "No staged changes to generate commit message for")
	wsWantErr(t, c.post("/api/workspaces/ct-no-such-ws/git/generate-commit-message", map[string]any{}), 404, "Workspace not found")

	ctWriteFile(t, repo, "feature.go", "package x\n")
	c.post(p+"/git/stage-all", map[string]any{}).Want(200)
	llm.On(bodyHas("generates concise git commit messages"), mockllm.Reply{Text: `"feat: add feature file"`})
	assertShape(t, "commit message", c.post(p+"/git/generate-commit-message", map[string]any{}).Want(200).Obj(), obj{"message": "feat: add feature file"})
	req, ok := llm.WaitFor(time.Second, bodyHas("generates concise git commit messages"))
	if !ok || !bytes.Contains(req.Body, []byte("feature.go")) {
		t.Fatal("the staged diff was not sent to the tool model")
	}
}

func TestCtWorkspacesWorktrees(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	repo := ctGitRepo(t)
	parent := ctWorkspace(t, c, repo)
	id := str(parent["id"])
	p := "/api/workspaces/" + esc(id)
	base := filepath.Dir(repo)

	// route: GET /api/workspaces/:id/git/worktrees
	wl := c.get(p + "/git/worktrees").Want(200).Obj()
	assertShape(t, "worktrees", wl, obj{"worktrees": arr{obj{"path": "string", "head": "string", "branch": "string|null", "isMain": "bool", "isLocked": "bool"}}})
	if len(wl["worktrees"].([]any)) != 1 || dig(wl, "worktrees", 0, "path") != repo || dig(wl, "worktrees", 0, "isMain") != true {
		t.Fatalf("worktrees = %v", wl)
	}
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/git/worktrees"), 404, "Workspace not found")

	// route: POST /api/workspaces/:id/git/worktrees
	wsWantErr(t, c.post(p+"/git/worktrees", map[string]any{}), 400, "Branch name is required")
	wsWantErr(t, c.post("/api/workspaces/ct-no-such-ws/git/worktrees", map[string]any{"branch": "x"}), 404, "Workspace not found")
	create := func(branch string, extra map[string]any) map[string]any {
		t.Helper()
		body := map[string]any{"branch": branch, "path": filepath.Join(base, "wt-"+branch), "runSetup": false}
		for k, v := range extra {
			body[k] = v
		}
		r := c.post(p+"/git/worktrees", body).Want(200).Obj()
		cid := str(dig(r, "workspace", "id"))
		wtPath := str(r["worktreePath"])
		t.Cleanup(func() {
			c.delBody(p+"/git/worktrees", map[string]any{"worktreePath": wtPath, "force": true})
			c.del("/api/workspaces/" + esc(cid))
		})
		return r
	}
	mark := ws.mark()
	kr := create("wt-keep", nil)
	assertShape(t, "worktree create", kr, obj{"workspace": workspaceShape, "worktreePath": filepath.Join(base, "wt-wt-keep"), "branch": "wt-keep", "setupResult": "null"})
	child := kr["workspace"].(map[string]any)
	cid := str(child["id"])
	if child["isWorktree"] != true || child["parentWorkspaceId"] != id || child["worktreeBranch"] != "wt-keep" ||
		child["name"] != str(parent["name"])+" (wt-keep)" || child["path"] != kr["worktreePath"] {
		t.Fatalf("worktree workspace = %v", child)
	}
	if s, _ := ctReadFile(t, str(kr["worktreePath"]), "README.md"); s != "# ct\n" {
		t.Fatalf("worktree checkout README.md = %q", s)
	}
	if !strings.Contains(ctGit(t, repo, "worktree", "list"), "wt-wt-keep") {
		t.Fatal("git does not list the worktree")
	}
	if n := len(c.get(p + "/git/worktrees").Want(200).Obj()["worktrees"].([]any)); n != 2 {
		t.Fatalf("worktrees after create = %d", n)
	}
	// Other windows learn about it the same way as POST /api/workspaces.
	ws.waitFor(mark, 5*time.Second, "workspace_created", wsEvent("workspace_created", cid))
	if g := c.get("/api/workspaces/" + esc(cid)).Want(200).Obj(); g["isWorktree"] != true {
		t.Fatalf("GET worktree workspace = %v", g)
	}
	// An existing branch can be checked out without creating it.
	ctGit(t, repo, "branch", "existing")
	ex := create("existing", map[string]any{"createBranch": false})
	if ex["branch"] != "existing" {
		t.Fatalf("existing-branch worktree = %v", ex)
	}

	// existingPath: a worktree made outside Alma becomes a worktree
	// workspace as it is, and the same one on a second ask.
	outside := filepath.Join(base, "wt-outside")
	ctGit(t, repo, "worktree", "add", "-b", "outside", outside)
	t.Cleanup(func() { _, _ = ctGitTry(repo, "worktree", "remove", "--force", outside) })
	wsWantErr(t, c.post(p+"/git/worktrees", map[string]any{"existingPath": ""}), 400, "Worktree path is required")
	wsWantErr(t, c.post(p+"/git/worktrees", map[string]any{"existingPath": repo}), 400, "Not a worktree of this project")
	mark = ws.mark()
	adr := c.post(p+"/git/worktrees", map[string]any{"existingPath": outside}).Want(200).Obj()
	assertShape(t, "worktree adopt", adr, obj{"workspace": workspaceShape, "worktreePath": outside, "branch": "outside", "setupResult": "null"})
	adw := adr["workspace"].(map[string]any)
	adid := str(adw["id"])
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(adid)) })
	if adw["isWorktree"] != true || adw["parentWorkspaceId"] != id || adw["worktreeBranch"] != "outside" ||
		adw["name"] != str(parent["name"])+" (outside)" || adw["path"] != outside {
		t.Fatalf("adopted worktree workspace = %v", adw)
	}
	ws.waitFor(mark, 5*time.Second, "workspace_created (adopt)", wsEvent("workspace_created", adid))
	if again := c.post(p+"/git/worktrees", map[string]any{"existingPath": outside}).Want(200).Obj(); dig(again, "workspace", "id") != adid {
		t.Fatalf("second adopt = %v, want workspace %s", again, adid)
	}
	c.delBody(p+"/git/worktrees", map[string]any{"worktreePath": outside, "force": true}).Want(200)

	// route: POST /api/workspaces/:id/worktree/cleanup
	wsWantErr(t, c.post(p+"/worktree/cleanup", map[string]any{"action": "keep"}), 400, "Workspace is not a worktree")
	wsWantErr(t, c.post("/api/workspaces/ct-no-such-ws/worktree/cleanup", map[string]any{"action": "keep"}), 404, "Workspace not found")
	cp := "/api/workspaces/" + esc(cid)
	wsWantErr(t, c.post(cp+"/worktree/cleanup", map[string]any{"action": "bogus"}), 400, "Invalid action. Must be keep, delete, or archive")
	assertShape(t, "cleanup keep", c.post(cp+"/worktree/cleanup", map[string]any{"action": "keep"}).Want(200).Obj(), obj{"success": true, "action": "keep"})
	if g := c.get(cp).Want(200).Obj(); g["prNumber"] != nil || g["prState"] != nil {
		t.Fatalf("after keep = %v", g)
	}

	// route: DELETE /api/workspaces/:id/git/worktrees
	wsWantErr(t, c.delBody(p+"/git/worktrees", map[string]any{}), 400, "Worktree path is required")
	mark = ws.mark()
	assertShape(t, "delete worktree", c.delBody(p+"/git/worktrees", map[string]any{"worktreePath": kr["worktreePath"]}).Want(200).Obj(), obj{"success": true})
	if _, err := os.Stat(str(kr["worktreePath"])); !os.IsNotExist(err) {
		t.Fatalf("worktree folder still there: %v", err)
	}
	// deleteWorkspace defaults to true: the worktree's row goes with it.
	ws.waitFor(mark, 5*time.Second, "workspace_deleted (DELETE git/worktrees)", wsEvent("workspace_deleted", cid))
	c.get(cp).Want(404)
	// deleteWorkspace:false keeps the workspace row.
	exPath := str(ex["worktreePath"])
	exID := str(dig(ex, "workspace", "id"))
	c.delBody(p+"/git/worktrees", map[string]any{"worktreePath": exPath, "deleteWorkspace": false}).Want(200)
	c.get("/api/workspaces/" + esc(exID)).Want(200)
	c.del("/api/workspaces/" + esc(exID)).Want(204)

	// delete: worktree and workspace go.
	dr := create("wt-del", nil)
	did := str(dig(dr, "workspace", "id"))
	mark = ws.mark()
	assertShape(t, "cleanup delete", c.post("/api/workspaces/"+esc(did)+"/worktree/cleanup", map[string]any{"action": "delete"}).Want(200).Obj(),
		obj{"success": true, "action": "delete"})
	c.get("/api/workspaces/" + esc(did)).Want(404)
	if _, err := os.Stat(str(dr["worktreePath"])); !os.IsNotExist(err) {
		t.Fatalf("worktree folder still there after cleanup delete: %v", err)
	}
	ws.waitFor(mark, 5*time.Second, "workspace_deleted (cleanup)", wsEvent("workspace_deleted", did))

	// archive: also deletes the worktree's threads, announcing each.
	ar := create("wt-arch", nil)
	aid := str(dig(ar, "workspace", "id"))
	th := ctThread(t, c, map[string]any{"workspaceId": aid})
	tid := str(th["id"])
	mark = ws.mark()
	assertShape(t, "cleanup archive", c.post("/api/workspaces/"+esc(aid)+"/worktree/cleanup", map[string]any{"action": "archive"}).Want(200).Obj(),
		obj{"success": true, "action": "archive"})
	ws.waitFor(mark, 5*time.Second, "thread_deleted", wsEvent("thread_deleted", tid))
	c.get("/api/threads/" + esc(tid)).Want(404)
	c.get("/api/workspaces/" + esc(aid)).Want(404)
	if n := len(c.get(p + "/git/worktrees").Want(200).Obj()["worktrees"].([]any)); n != 1 {
		t.Fatalf("worktrees left = %d, want 1", n)
	}
}

func TestCtWorkspacesGitHubOffline(t *testing.T) {
	// Only the branches that answer before gh is run: a workspace with no
	// PR and no worktree branch.
	c := newClient(t)
	id := str(ctWorkspace(t, c, ctGitRepo(t))["id"])
	p := "/api/workspaces/" + esc(id)

	// route: GET /api/workspaces/:id/github/pr
	if r := c.get(p + "/github/pr").Want(200); strings.TrimSpace(string(r.Body)) != "null" {
		t.Fatalf("pr of a plain workspace = %s", r.Body)
	}
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/github/pr"), 404, "Workspace not found")
	// route: POST /api/workspaces/:id/github/pr
	wsWantErr(t, c.post(p+"/github/pr", map[string]any{"title": "x"}), 400, "Workspace is not a worktree")
	wsWantErr(t, c.post("/api/workspaces/ct-no-such-ws/github/pr", map[string]any{}), 404, "Workspace not found")
	// route: POST /api/workspaces/:id/github/pr/merge
	wsWantErr(t, c.post(p+"/github/pr/merge", map[string]any{}), 400, "No PR associated with this workspace")
	// route: POST /api/workspaces/:id/github/pr/close
	wsWantErr(t, c.post(p+"/github/pr/close", map[string]any{}), 400, "No PR associated with this workspace")
	// route: GET /api/workspaces/:id/github/pr/refresh
	wsWantErr(t, c.get(p+"/github/pr/refresh"), 400, "No PR associated with this workspace")
	// route: GET /api/workspaces/:id/github/ci-logs
	wsWantErr(t, c.get(p+"/github/ci-logs"), 400, "No PR associated with this workspace")
	for _, r := range []*ctResp{
		c.post("/api/workspaces/ct-no-such-ws/github/pr/merge", map[string]any{}),
		c.post("/api/workspaces/ct-no-such-ws/github/pr/close", map[string]any{}),
		c.get("/api/workspaces/ct-no-such-ws/github/pr/refresh"),
		c.get("/api/workspaces/ct-no-such-ws/github/ci-logs"),
	} {
		wsWantErr(t, r, 404, "Workspace not found")
	}
}

func TestCtWorkspacesProjectCard(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	dir := ctTempDir(t)
	w := ctWorkspace(t, c, dir)
	id := str(w["id"])
	p := "/api/workspaces/" + esc(id)
	selfURI := "alma://project/" + id

	// route: GET /api/workspaces/:id/project-card
	assertShape(t, "card (empty)", c.get(p+"/project-card").Want(200).Obj(), obj{"card": "null", "config": "null"})
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/project-card"), 404, "Workspace not found")

	// route: PUT /api/workspaces/:id/project-card
	mark := ws.mark()
	card := c.put(p+"/project-card", map[string]any{
		"brief": "ct brief", "focus": "ct focus",
		"resume": []any{map[string]any{"uri": selfURI}, map[string]any{"uri": "not a uri", "label": "x"}},
	}).Want(200).Obj()
	assertShape(t, "card", card, obj{"card": obj{"brief": "ct brief", "focus": "ct focus", "resume": arr{obj{"uri": "string", "label": "string"}}, "updatedAt": "string", "confirmedAt": "string|null"}})
	if res := dig(card, "card", "resume").([]any); len(res) != 1 || dig(res, 0, "uri") != selfURI {
		t.Fatalf("resume = %v (invalid uris are dropped)", res)
	}
	ws.waitFor(mark, 5*time.Second, "workspace_updated (card)", wsEvent("workspace_updated", id))
	if g := c.get(p + "/project-card").Want(200).Obj(); dig(g, "card", "brief") != "ct brief" {
		t.Fatalf("card not persisted: %v", g)
	}
	wsWantErr(t, c.put("/api/workspaces/ct-no-such-ws/project-card", map[string]any{"brief": "x"}), 404, "Workspace not found")

	// route: POST /api/workspaces/:id/project-card/propose
	wsWantErr(t, c.post(p+"/project-card/propose", map[string]any{}), 400, "A proposal needs at least one of brief/focus/resume")
	mark = ws.mark()
	pr := c.post(p+"/project-card/propose", map[string]any{"focus": "next focus"}).Want(200).Obj()
	assertShape(t, "proposal", pr, obj{"card": obj{"brief": "ct brief", "focus": "ct focus", "proposal": obj{"focus": "next focus", "reason": "proposed update", "proposedAt": "string"}}})
	ws.waitFor(mark, 5*time.Second, "workspace_updated (proposal)", wsEvent("workspace_updated", id))

	// route: POST /api/workspaces/:id/project-card/resolve-proposal
	acc := c.post(p+"/project-card/resolve-proposal", map[string]any{"accept": true}).Want(200).Obj()
	if dig(acc, "card", "focus") != "next focus" || dig(acc, "card", "proposal") != nil {
		t.Fatalf("accepted proposal = %v", acc)
	}
	wsWantErr(t, c.post(p+"/project-card/resolve-proposal", map[string]any{"accept": true}), 404, "No pending proposal")
	c.post(p+"/project-card/propose", map[string]any{"brief": "rejected brief", "reason": "ct reason"}).Want(200)
	if g := c.get(p + "/project-card").Want(200).Obj(); dig(g, "card", "proposal", "reason") != "ct reason" {
		t.Fatalf("pending proposal not persisted: %v", g)
	}
	rej := c.post(p+"/project-card/resolve-proposal", map[string]any{"accept": false}).Want(200).Obj()
	if dig(rej, "card", "brief") != "ct brief" || dig(rej, "card", "proposal") != nil {
		t.Fatalf("rejected proposal = %v", rej)
	}

	// route: PUT /api/workspaces/:id/project-config
	mark = ws.mark()
	cfg := c.put(p+"/project-config", map[string]any{
		"defaultModel": "ct-p:ct-m", "preferredAgents": []string{"ct-agent"},
		"restricted": map[string]any{"tools": []string{"ct-tool"}},
	}).Want(200).Obj()
	assertShape(t, "config", cfg, obj{"config": obj{"defaultModel": "ct-p:ct-m", "preferredAgents": arr{"string"}, "restricted": obj{"tools": arr{"string"}}, "updatedAt": "string"}})
	ws.waitFor(mark, 5*time.Second, "workspace_updated (config)", wsEvent("workspace_updated", id))
	if g := c.get(p + "/project-card").Want(200).Obj(); dig(g, "config", "defaultModel") != "ct-p:ct-m" {
		t.Fatalf("config not persisted: %v", g)
	}
	wsWantErr(t, c.put("/api/workspaces/ct-no-such-ws/project-config", map[string]any{}), 404, "Workspace not found")
}

func TestCtWorkspacesConsultDraft(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	dir := ctTempDir(t)
	id := str(ctWorkspace(t, c, dir)["id"])
	p := "/api/workspaces/" + esc(id)
	file := filepath.Join(dir, ".alma", "project-card-consult.json")

	// route: GET /api/workspaces/:id/project-card/consult
	assertShape(t, "consult (empty)", c.get(p+"/project-card/consult").Want(200).Obj(),
		obj{"transcript": obj{"version": float64(1), "messages": arr{}}, "file": file})
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/project-card/consult"), 404, "Workspace not found")

	// route: POST /api/workspaces/:id/project-card/consult
	wsWantErr(t, c.post(p+"/project-card/consult", map[string]any{"question": "  "}), 400, "question is required")
	llm.On(mockllm.MatchUserText("ct-consult-ask"), mockllm.Reply{Text: "ct consult answer"})
	llm.On(mockllm.MatchUserText("ct-consult-fail"), mockllm.Reply{Status: 400, ErrorMessage: "ct consult refused"})
	ans := c.post(p+"/project-card/consult", map[string]any{"question": "ct-consult-ask what next?", "model": model}).Want(200).Obj()
	assertShape(t, "consult answer", ans, obj{
		"answer":     obj{"id": "string", "role": "assistant", "content": "ct consult answer", "at": "string", "model": model},
		"transcript": obj{"version": float64(1), "messages": arr{obj{"id": "string", "role": "string", "content": "string", "at": "string"}}},
	})
	if n := len(dig(ans, "transcript", "messages").([]any)); n != 2 {
		t.Fatalf("transcript has %d messages, want 2", n)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("transcript file: %v", err)
	}
	if g := c.get(p + "/project-card/consult").Want(200).Obj(); len(dig(g, "transcript", "messages").([]any)) != 2 {
		t.Fatalf("transcript not persisted: %v", g)
	}
	// A model error is 502; the question is kept.
	fail := c.post(p+"/project-card/consult", map[string]any{"question": "ct-consult-fail please", "model": model}).Want(502).Obj()
	if str(fail["error"]) == "" || len(dig(fail, "transcript", "messages").([]any)) != 3 {
		t.Fatalf("consult failure = %v", fail)
	}
	if msgs := dig(c.get(p+"/project-card/consult").Want(200).Obj(), "transcript", "messages").([]any); len(msgs) != 3 || dig(msgs, 2, "content") != "ct-consult-fail please" {
		t.Fatalf("failed question not persisted: %v", msgs)
	}

	// route: DELETE /api/workspaces/:id/project-card/consult
	assertShape(t, "consult cleared", c.del(p+"/project-card/consult").Want(200).Obj(), obj{"transcript": obj{"version": float64(1), "messages": arr{}}})
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("transcript file after delete: %v", err)
	}
	if n := len(dig(c.get(p+"/project-card/consult").Want(200).Obj(), "transcript", "messages").([]any)); n != 0 {
		t.Fatalf("messages after delete = %d", n)
	}

	// route: POST /api/workspaces/:id/project-card/draft
	wsWantErr(t, c.post("/api/workspaces/ct-no-such-ws/project-card/draft", map[string]any{"hint": "x"}), 404, "Workspace not found")
	c.put(p+"/project-config", map[string]any{"defaultModel": model}).Want(200)
	llm.On(bodyHas("ct-draft-ok"), mockllm.Reply{Text: `Here: {"brief":"drafted brief","focus":"drafted focus"}`})
	llm.On(bodyHas("ct-draft-garbage"), mockllm.Reply{Text: "no json here"})
	llm.On(bodyHas("ct-draft-empty"), mockllm.Reply{Text: `{"brief":"","focus":""}`})
	wsWantErr(t, c.post(p+"/project-card/draft", map[string]any{"hint": "ct-draft-garbage"}), 502, model+" returned unparseable output — try again.")
	wsWantErr(t, c.post(p+"/project-card/draft", map[string]any{"hint": "ct-draft-empty"}), 502, "Draft came back empty — try again.")
	dr := c.post(p+"/project-card/draft", map[string]any{"hint": "ct-draft-ok"}).Want(200).Obj()
	assertShape(t, "draft", dr, obj{"card": obj{"proposal": obj{
		"brief": "drafted brief", "focus": "drafted focus", "source": "draft",
		"reason": `Drafted from your hint: "ct-draft-ok"`, "proposedAt": "string",
	}}})
	if req, ok := llm.WaitFor(time.Second, bodyHas("ct-draft-ok")); !ok || !bytes.Contains(req.Body, []byte("You draft project cards")) {
		t.Fatal("draft did not use the draft system prompt")
	}
	// Drafts are proposals only.
	if g := c.get(p + "/project-card").Want(200).Obj(); dig(g, "card", "brief") != nil && dig(g, "card", "brief") != "" {
		t.Fatalf("draft changed the confirmed card: %v", g)
	}
}

func TestCtWorkspacesPinnedReferences(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	id := str(ctWorkspace(t, c, ctTempDir(t))["id"])
	p := "/api/workspaces/" + esc(id)
	selfURI := "alma://project/" + id

	// route: GET /api/workspaces/:id/pinned-references
	pe := c.get(p + "/pinned-references").Want(200).Obj()
	wantEmpty(t, "own pins", pe["own"])
	wantEmpty(t, "effective pins", pe["effective"])
	wsWantErr(t, c.get("/api/workspaces/ct-no-such-ws/pinned-references"), 404, "Workspace not found")

	// route: PUT /api/workspaces/:id/pinned-references
	wsWantErr(t, c.put(p+"/pinned-references", map[string]any{"pins": "x"}), 400, "pins must be an array of {uri,label}")
	many := make([]any, 33)
	for i := range many {
		many[i] = map[string]any{"uri": selfURI, "label": "x"}
	}
	wsWantErr(t, c.put(p+"/pinned-references", map[string]any{"pins": many}), 400, "too many pins (max 32)")
	wsWantErr(t, c.put(p+"/pinned-references", map[string]any{"pins": []any{map[string]any{"uri": "nope"}}}), 400, "invalid reference uri: nope")
	wsWantErr(t, c.put(p+"/pinned-references", map[string]any{"pins": []any{map[string]any{"label": "x"}}}), 400, "invalid reference uri: (empty)")
	wsWantErr(t, c.put("/api/workspaces/ct-no-such-ws/pinned-references", map[string]any{"pins": []any{}}), 404, "Workspace not found")

	mark := ws.mark()
	r := c.put(p+"/pinned-references", map[string]any{"pins": []any{
		map[string]any{"uri": selfURI, "label": "Self"},
		map[string]any{"uri": selfURI, "label": "dup"},
		map[string]any{"uri": "alma://thread/ct-pinned-thread"},
	}}).Want(200).Obj()
	own, _ := r["own"].([]any)
	if len(own) != 2 || dig(own, 0, "label") != "Self" || dig(own, 1, "uri") != "alma://thread/ct-pinned-thread" || dig(own, 1, "label") != "alma://thread/ct-pinned-thread" {
		t.Fatalf("pins = %v", r)
	}
	// Like every other workspace-row write, pinning broadcasts the row.
	ev := ws.waitFor(mark, 5*time.Second, "workspace_updated", wsEvent("workspace_updated", id))
	if pr, _ := dig(ev, "data", "pinnedReferences").(string); !strings.Contains(pr, "ct-pinned-thread") {
		t.Fatalf("workspace_updated = %v", ev)
	}
	g := c.get(p + "/pinned-references").Want(200).Obj()
	assertShape(t, "pins", g, obj{"own": arr{obj{"uri": "string", "label": "string"}}, "effective": arr{obj{"uri": "string", "label": "string"}}})
	if len(g["own"].([]any)) != 2 || len(g["effective"].([]any)) < 2 {
		t.Fatalf("pins not persisted: %v", g)
	}
	c.put(p+"/pinned-references", map[string]any{"pins": []any{}}).Want(200)
	if n := len(c.get(p + "/pinned-references").Want(200).Obj()["own"].([]any)); n != 0 {
		t.Fatalf("pins after clearing = %d", n)
	}
}
