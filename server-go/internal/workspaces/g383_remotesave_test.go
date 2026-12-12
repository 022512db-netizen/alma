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

// G383: saving a remote workspace's file is its host daemon's writeFile,
// answered in Go as Node's writeTextFile instead of waking Node.
func TestG383RemoteSaveFile(t *testing.T) {
	t.Setenv("ALMA_NODE_REMOTE_FILES", "")
	db := prCheckoutDB(t)
	for _, w := range [][3]string{{"r", "/srv/proj/", "h1"}, {"tilde", "~/proj", "h1"}} {
		if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES (?, ?, 'p', ?, 1, 0, 'c', 'u')`, w[0], w[1], w[2]); err != nil {
			t.Fatal(err)
		}
	}
	var calls []string
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	if _, err := routetest.Do(t, r, http.MethodPut, "/api/workspaces/r/files/a.md", `{"content":"x"}`); httpx.DeferWhy(err) != "remote workspace file" {
		t.Errorf("no RemoteCall: %v", err)
	}
	s.RemoteCall = func(_ context.Context, host, method string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
		p, _ := params["path"].(string)
		b, _ := base64.StdEncoding.DecodeString(params["b64"].(string))
		calls = append(calls, method+" "+p+" "+string(b)+" "+jsonx.MarshalString(params["mkdirp"]))
		if strings.HasSuffix(p, "ro.md") {
			return nil, &remotehosts.DaemonError{Code: "EACCES", Message: "EACCES: permission denied, open '" + p + "'"}
		}
		return json.RawMessage(`{}`), nil
	}
	for _, c := range []struct {
		target, body string
		code         int
		want         string
	}{
		{"/api/workspaces/r/files/docs/a.md", `{"content":"héllo"}`, 200, `{"success":true,"bytes":6}`},
		{"/api/workspaces/r/files/%2Fsrv%2Fproj%2Fb.md", `{"content":""}`, 200, `{"success":true,"bytes":0}`},
		{"/api/workspaces/r/files/%2Fetc%2Fpasswd", `{"content":"x"}`, 403, `{"error":"Access denied"}`},
		{"/api/workspaces/r/files/a%2F..%2F..%2Fx", `{"content":"x"}`, 403, `{"error":"Access denied"}`},
		{"/api/workspaces/r/files/ro.md", `{"content":"x"}`, 500, `{"error":"Failed to save file: EACCES: permission denied, open '/srv/proj/ro.md'"}`},
		{"/api/workspaces/r/files/a.md", `{"content":5}`, 400, `{"error":"content must be a string"}`},
	} {
		if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodPut, c.target, c.body, c.code)); got != c.want {
			t.Errorf("%s: %s, want %s", c.target, got, c.want)
		}
	}
	if got := strings.Join(calls, ","); got != "writeFile /srv/proj/docs/a.md héllo true,writeFile /srv/proj/b.md  true,writeFile /srv/proj/ro.md x true" {
		t.Errorf("calls %s", got)
	}
	if _, err := routetest.Do(t, r, http.MethodPut, "/api/workspaces/tilde/files/a.md", `{"content":"x"}`); httpx.DeferWhy(err) != "remote workspace file" {
		t.Errorf("relative root: %v", err)
	}
	t.Setenv("ALMA_NODE_REMOTE_FILES", "1")
	if _, err := routetest.Do(t, r, http.MethodPut, "/api/workspaces/r/files/a.md", `{"content":"x"}`); !errors.Is(err, errDefer) {
		t.Errorf("kill switch: %v", err)
	}
}
