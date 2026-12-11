package herdr

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// g312Schema is the workspaces table, enough for resolveHostIdForPath.
const g312Schema = `CREATE TABLE workspaces ("id", "path", "name", "icon", "remote_host_id",
	"is_temporary" INTEGER NOT NULL DEFAULT 0, "show_in_list" INTEGER NOT NULL DEFAULT 1,
	"is_session" INTEGER NOT NULL DEFAULT 0, "is_worktree" INTEGER NOT NULL DEFAULT 0,
	"parent_workspace_id", "worktree_branch", "auto_worktree" INTEGER NOT NULL DEFAULT 0,
	"auto_worktree_base_branch", "pr_number", "pr_url", "pr_state", "pr_base_branch",
	"pinned_references", "project_card", "project_config", "archived_at", "additional_paths",
	"created_at", "updated_at")`

// g312Nodes is a listing as "path:type" (a folder's children count after
// a slash), in order.
func g312Nodes(t *testing.T, v any) []string {
	t.Helper()
	var out []string
	l, _ := v.([]any)
	for _, n := range l {
		o := n.(*jsonx.Object)
		e := jsonx.ToString(o.Val("path")) + ":" + jsonx.ToString(o.Val("type"))
		if kids, ok := o.Val("children").([]any); ok {
			e += "/" + strconv.Itoa(len(kids))
		} else if _, ok := o.Val("modifiedAt").(string); !ok || o.Val("size") == nil {
			e += "?"
		}
		out = append(out, e)
	}
	return out
}

// G312: the pane's folder a level at a time, as the phones read it; a
// remote host's tree; Node's 500s; any file type. Every OS.
func TestG312PaneFolder(t *testing.T) {
	proj := t.TempDir()
	for _, d := range []string{"src/lib", "src/Users", "Users", "node_modules/x", ".git", ".hidden", "zz"} {
		if err := os.MkdirAll(filepath.Join(proj, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"b.txt", "A.md", "src/a.go", "src/lib/x.ts", "clip.mp4", "data.bin3"} {
		write(t, filepath.Join(proj, filepath.FromSlash(f)), "data")
	}
	cwd := proj
	s := &Service{PaneCwd: func(context.Context, string) (string, bool, error) { return cwd, true, nil }}
	db := routetest.DB(t, g312Schema)
	s.DB = func() *sql.DB { return db }
	reg := router.New("")
	s.Register(reg)
	get := func(target string, status int) *jsonx.Object {
		t.Helper()
		return routetest.Obj(t, reg, "GET", target, "", status)
	}

	// The top level: folders first, then files; shadow roots, build
	// folders and dotfiles left out; subfolders unread.
	o := get("/api/herdr/files?pane=p&dir=", 200)
	if o.Val("root") != proj || o.Val("dir") != "" {
		t.Fatalf("top: %s", jsonx.MarshalString(o))
	}
	if got, exp := g312Nodes(t, o.Val("files")), []string{"src:directory/0", "zz:directory/0", "A.md:file", "b.txt:file", "clip.mp4:file", "data.bin3:file"}; !reflect.DeepEqual(got, exp) {
		t.Fatalf("top: %q", got)
	}
	// One folder down, its paths with / on every OS (#553); a Users
	// folder below the top is the project's own.
	for _, dir := range []string{"src", "/src/", `src\`} {
		o = get("/api/herdr/files?pane=p&dir="+strings.ReplaceAll(dir, `\`, "%5C"), 200)
		if got, exp := g312Nodes(t, o.Val("files")), []string{"src/lib:directory/0", "src/Users:directory/0", "src/a.go:file"}; o.Val("dir") != "src" || !reflect.DeepEqual(got, exp) {
			t.Fatalf("%q: %s %q", dir, jsonx.MarshalString(o.Val("dir")), got)
		}
	}
	o = get("/api/herdr/files?pane=p&dir=src/lib", 200)
	if got := g312Nodes(t, o.Val("files")); !reflect.DeepEqual(got, []string{"src/lib/x.ts:file"}) {
		t.Fatalf("src/lib: %q", got)
	}
	o = get("/api/herdr/files?pane=p&dir=&showHiddenFiles=true", 200)
	if got := g312Nodes(t, o.Val("files")); len(got) == 0 || got[0] != ".hidden:directory/0" {
		t.Fatalf("hidden: %q", got)
	}
	for _, dir := range []string{"missing", "b.txt", "..", "src/../.."} {
		if o := get("/api/herdr/files?pane=p&dir="+dir, 404); o.Val("error") != "folder not found" {
			t.Fatalf("%q: %s", dir, jsonx.MarshalString(o))
		}
	}
	// The whole tree, as an older phone asks for it: no dir in the answer.
	o = get("/api/herdr/files?pane=p", 200)
	if o.Has("dir") {
		t.Fatalf("whole tree echoed dir")
	}
	src := o.Val("files").([]any)[0].(*jsonx.Object)
	if got := g312Nodes(t, src.Val("children")); !reflect.DeepEqual(got, []string{"src/lib:directory/1", "src/Users:directory/0", "src/a.go:file"}) {
		t.Fatalf("whole tree: %q", got)
	}

	// A folder read as text is Node's EISDIR; any extension is served.
	if o := get("/api/herdr/files/content?pane=p&path=src", 500); o.Val("error") != "EISDIR: illegal operation on a directory, read" {
		t.Fatalf("content of a folder: %s", jsonx.MarshalString(o))
	}
	for f, typ := range map[string]string{"clip.mp4": "application/mp4", "data.bin3": "application/octet-stream", "A.md": "text/markdown; charset=utf-8"} {
		if w := want(t, reg, "GET", "/api/herdr/files/binary?pane=p&path="+f, "", "", 200); w.Header().Get("Content-Type") != typ || w.Body.String() != "data" {
			t.Fatalf("%s: %v", f, w.Header())
		}
	}

	// The folder is a remote host's workspace: its daemon's tree, once
	// for the whole tree and for the top level; a subfolder is read here.
	realDir, _ := realpath(proj)
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, created_at, updated_at) VALUES ('w', ?, 'R', 'h1', 'c', 'u')`, realDir); err != nil {
		t.Fatal(err)
	}
	var calls []string
	remoteErr := error(nil)
	s.RemoteTree = func(_ context.Context, host, p string, hidden bool) (any, error) {
		calls = append(calls, host+"|"+p+"|"+strconv.FormatBool(hidden))
		if remoteErr != nil {
			return nil, remoteErr
		}
		return []any{obj("name", "r", "path", "r", "type", "file")}, nil
	}
	o = get("/api/herdr/files?pane=p&showHiddenFiles=true", 200)
	get("/api/herdr/files?pane=p&dir=", 200)
	if got := g312Nodes(t, o.Val("files")); !reflect.DeepEqual(got, []string{"r:file?"}) || !reflect.DeepEqual(calls, []string{"h1|" + realDir + "|true", "h1|" + realDir + "|false"}) {
		t.Fatalf("remote: %q %q", got, calls)
	}
	if got := g312Nodes(t, get("/api/herdr/files?pane=p&dir=src/lib", 200).Val("files")); !reflect.DeepEqual(got, []string{"src/lib/x.ts:file"}) || len(calls) != 2 {
		t.Fatalf("remote subfolder: %q %q", got, calls)
	}
	remoteErr = errors.New("Remote file operation timed out (tree) — the SSH connection may have dropped.")
	if o := get("/api/herdr/files?pane=p", 500); o.Val("error") != remoteErr.Error() {
		t.Fatalf("remote error: %s", jsonx.MarshalString(o))
	}
}
