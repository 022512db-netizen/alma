package workspaces

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/remotehosts"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G384: a remote workspace's new file, new folder, rename, copy, move and
// delete go through its host daemon in Go, as Node's remote branches do.
func TestG384RemoteFileOps(t *testing.T) {
	t.Setenv("ALMA_NODE_REMOTE_FILES", "")
	db := prCheckoutDB(t)
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES ('r', '/srv/proj', 'p', 'h1', 1, 0, 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	var calls []string
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	if _, err := routetest.Do(t, r, http.MethodDelete, "/api/workspaces/r/files/a.md", ""); httpx.DeferWhy(err) != "remote workspace file" {
		t.Errorf("no RemoteCall: %v", err)
	}
	s.RemoteCall = func(_ context.Context, host, method string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		calls = append(calls, host+" "+method+" "+jsonx.MarshalString(params))
		p, _ := params["path"].(string)
		if from, ok := params["from"].(string); ok {
			p = from
		}
		switch {
		case strings.Contains(p, "gone"):
			return nil, &remotehosts.DaemonError{Code: "ENOENT", Message: "ENOENT: no such file or directory"}
		case strings.HasSuffix(p, "exists"):
			return nil, &remotehosts.DaemonError{Code: "EEXIST", Message: "EEXIST: file already exists"}
		case strings.HasSuffix(p, "busy"):
			return nil, &remotehosts.DaemonError{Code: "EBUSY", Message: "EBUSY: resource busy"}
		case method == "stat" && strings.HasSuffix(p, "dir"):
			return json.RawMessage(`{"type":"directory"}`), nil
		case method == "stat":
			return json.RawMessage(`{"type":"file","size":3}`), nil
		case method == "readFile":
			return json.RawMessage(`{"b64":"YWJj"}`), nil
		case method == "writeFile" && strings.HasSuffix(p, "old.md"):
			return json.RawMessage(`{"created":false}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	for _, c := range []struct {
		method, target, body string
		code                 int
		want                 string
	}{
		{"POST", "/api/workspaces/r/files/touch", `{"filePath":"n/new.md"}`, 200, `{"created":true}`},
		{"POST", "/api/workspaces/r/files/touch", `{"filePath":"old.md"}`, 200, `{"created":false}`},
		{"POST", "/api/workspaces/r/files/touch", `{"filePath":"/etc/x"}`, 403, `{"error":"Access denied"}`},
		{"POST", "/api/workspaces/r/files/touch", `{"filePath":"busy"}`, 500, `{"error":"Failed to create file: EBUSY: resource busy"}`},
		{"POST", "/api/workspaces/r/files/mkdir", `{"dirPath":"a/b"}`, 200, `{"success":true,"path":"a/b"}`},
		{"POST", "/api/workspaces/r/files/mkdir", `{"dirPath":"exists"}`, 409, `{"error":"Directory already exists"}`},
		{"POST", "/api/workspaces/r/files/mkdir", `{"dirPath":"../x"}`, 403, `{"error":"Access denied: path traversal detected"}`},
		{"POST", "/api/workspaces/r/files/rename", `{"oldPath":"d/a.md","newName":"b.md"}`, 200, `{"success":true,"newPath":"d/b.md"}`},
		{"POST", "/api/workspaces/r/files/rename", `{"oldPath":"d/a.md","newName":"../b.md"}`, 403, `{"error":"Access denied: path traversal detected"}`},
		{"POST", "/api/workspaces/r/files/rename", `{"oldPath":".","newName":"b"}`, 403, `{"error":"Access denied: path traversal detected"}`},
		{"POST", "/api/workspaces/r/files/rename", `{"oldPath":"gone.md","newName":"b.md"}`, 404, `{"error":"File not found"}`},
		{"POST", "/api/workspaces/r/files/copy", `{"sourcePath":"a.md","destinationPath":"c/a.md"}`, 200, `{"success":true,"destinationPath":"c/a.md"}`},
		{"POST", "/api/workspaces/r/files/copy", `{"sourcePath":"dir","destinationPath":"dir2"}`, 400, `{"error":"Copying directories is not supported on remote workspaces yet"}`},
		{"POST", "/api/workspaces/r/files/copy", `{"sourcePath":"gone","destinationPath":"x"}`, 404, `{"error":"Source file not found"}`},
		{"POST", "/api/workspaces/r/files/move", `{"sourcePath":"a.md","destinationPath":"/c/a.md"}`, 200, `{"success":true,"destinationPath":"/c/a.md"}`},
		{"POST", "/api/workspaces/r/files/move", `{"sourcePath":"busy","destinationPath":"x"}`, 500, `{"error":"Failed to move file: EBUSY: resource busy"}`},
		{"POST", "/api/workspaces/r/files/move", `{"sourcePath":"a.md","destinationPath":"../../x"}`, 403, `{"error":"Access denied: path traversal detected"}`},
		{"DELETE", "/api/workspaces/r/files/d/a.md", ``, 200, `{"success":true}`},
		{"DELETE", "/api/workspaces/r/files/gone.md", ``, 404, `{"error":"File not found"}`},
		{"DELETE", "/api/workspaces/r/files/busy", ``, 500, `{"error":"Failed to delete file: EBUSY: resource busy"}`},
	} {
		if got := jsonx.MarshalString(routetest.Obj(t, r, c.method, c.target, c.body, c.code)); got != c.want {
			t.Errorf("%s %s %s: %s, want %s", c.method, c.target, c.body, got, c.want)
		}
	}
	want := []string{
		`h1 writeFile {"b64":"","exclusive":true,"mkdirp":true,"path":"/srv/proj/n/new.md"}`,
		`h1 writeFile {"b64":"","exclusive":true,"mkdirp":true,"path":"/srv/proj/old.md"}`,
		`h1 writeFile {"b64":"","exclusive":true,"mkdirp":true,"path":"/srv/proj/busy"}`,
		`h1 mkdir {"path":"/srv/proj/a/b","recursive":true}`,
		`h1 mkdir {"path":"/srv/proj/exists","recursive":true}`,
		`h1 rename {"from":"/srv/proj/d/a.md","to":"/srv/proj/d/b.md"}`,
		`h1 rename {"from":"/srv/proj/gone.md","to":"/srv/proj/b.md"}`,
		`h1 stat {"path":"/srv/proj/a.md"}`,
		`h1 readFile {"path":"/srv/proj/a.md"}`,
		`h1 writeFile {"b64":"YWJj","mkdirp":true,"path":"/srv/proj/c/a.md"}`,
		`h1 stat {"path":"/srv/proj/dir"}`,
		`h1 stat {"path":"/srv/proj/gone"}`,
		`h1 rename {"from":"/srv/proj/a.md","to":"/srv/proj/c/a.md"}`,
		`h1 rename {"from":"/srv/proj/busy","to":"/srv/proj/x"}`,
		`h1 rm {"path":"/srv/proj/d/a.md","recursive":true}`,
		`h1 rm {"path":"/srv/proj/gone.md","recursive":true}`,
		`h1 rm {"path":"/srv/proj/busy","recursive":true}`,
	}
	if got := strings.Join(calls, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	t.Setenv("ALMA_NODE_REMOTE_FILES", "1")
	if _, err := routetest.Do(t, r, http.MethodPost, "/api/workspaces/r/files/mkdir", `{"dirPath":"a"}`); !errors.Is(err, errDefer) {
		t.Errorf("kill switch: %v", err)
	}
}
