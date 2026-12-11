package workspaces

import (
	"context"
	"database/sql"
	"encoding/base64"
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

// G380: a remote workspace's file content is its host daemon's stat and
// readFile, answered in Go as Node's getFileContent instead of waking Node.
func TestG380RemoteFileContent(t *testing.T) {
	t.Setenv("ALMA_NODE_REMOTE_FILES", "")
	db := prCheckoutDB(t)
	for _, w := range [][3]string{{"r", "/srv/proj", "h1"}, {"empty", "", "h1"}} {
		if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES (?, ?, 'p', ?, 1, 0, 'c', 'u')`, w[0], w[1], w[2]); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		"/srv/proj/src/a.ts": "const a = 1;\n",
		"/srv/proj/big.txt":  strings.Repeat("x", 2*1024*1024+1),
		"/etc/hosts":         "127.0.0.1 localhost\n",
	}
	var calls []string
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/r/files/src/a.ts", ""); httpx.DeferWhy(err) != "remote workspace file" {
		t.Errorf("no RemoteCall: %v", err)
	}
	s.RemoteCall = func(_ context.Context, host, method string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
		p, _ := params["path"].(string)
		calls = append(calls, method+" "+p)
		if host != "h1" || timeout != time.Minute {
			t.Errorf("call %s %v", host, timeout)
		}
		if p == "/srv/proj/dir" {
			if method == "stat" {
				return json.RawMessage(`{"type":"directory","size":4096,"mtimeMs":1}`), nil
			}
			return nil, &remotehosts.DaemonError{Code: "EISDIR", Message: "EISDIR: illegal operation on a directory, read"}
		}
		c, ok := files[p]
		if !ok {
			return nil, &remotehosts.DaemonError{Code: "ENOENT", Message: "ENOENT: no such file or directory, stat '" + p + "'"}
		}
		if method == "stat" {
			return json.RawMessage(`{"type":"file","size":` + jsonx.MarshalString(len(c)) + `,"mtimeMs":1}`), nil
		}
		return json.RawMessage(`{"b64":"` + base64.StdEncoding.EncodeToString([]byte(c)) + `","size":1,"mtimeMs":1}`), nil
	}
	for _, c := range []struct {
		target string
		code   int
		want   string
	}{
		{"/api/workspaces/r/files/src/a.ts", 200, `{"content":"const a = 1;\n","language":"typescript","size":13,"tooLarge":false,"truncated":false,"path":"src/a.ts"}`},
		{"/api/workspaces/r/files/src/a.ts?maxBytes=5", 200, `{"content":"const","language":"typescript","size":13,"tooLarge":false,"truncated":true,"path":"src/a.ts"}`},
		{"/api/workspaces/r/files/big.txt", 200, `{"content":"","language":"plaintext","size":2097153,"tooLarge":true,"truncated":false,"path":"big.txt"}`},
		{"/api/workspaces/r/files/nope.md", 404, `{"error":"File not found"}`},
		{"/api/workspaces/r/files/dir", 500, `{"error":"Failed to get file content: EISDIR: illegal operation on a directory, read"}`},
		{"/api/workspaces/r/files/src/..%2F..%2Fx", 403, `{"error":"Access denied"}`},
	} {
		if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, c.target, "", c.code)); got != c.want {
			t.Errorf("%s: %s, want %s", c.target, got, c.want)
		}
	}
	if got := strings.Join(calls, ","); got != "stat /srv/proj/src/a.ts,readFile /srv/proj/src/a.ts,stat /srv/proj/src/a.ts,readFile /srv/proj/src/a.ts,stat /srv/proj/big.txt,stat /srv/proj/nope.md,stat /srv/proj/dir,readFile /srv/proj/dir" {
		t.Errorf("calls %s", got)
	}
	if !posixWithin("~/p", "~/p/a") || posixWithin("~/p", "~/q") || !posixWithin("/", "/etc") || posixWithin("/srv/proj", "/srv/projx") {
		t.Error("posixWithin")
	}
	for _, target := range []string{"/api/workspaces/empty/files/a.ts", "/api/workspaces/r/files/src%2F"} {
		if _, err := routetest.Do(t, r, http.MethodGet, target, ""); httpx.DeferWhy(err) != "remote workspace file" {
			t.Errorf("%s: %v", target, err)
		}
	}
	t.Setenv("ALMA_NODE_REMOTE_FILES", "1")
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/r/files/src/a.ts", ""); !errors.Is(err, errDefer) {
		t.Errorf("kill switch: %v", err)
	}
}
