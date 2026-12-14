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

// G382: a remote workspace's binary file is its host daemon's readFile,
// served in Go as Node's getWorkspaceFileBinary instead of waking Node.
func TestG382RemoteFileBinary(t *testing.T) {
	t.Setenv("ALMA_NODE_REMOTE_FILES", "")
	db := prCheckoutDB(t)
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES ('r', '/srv/proj', 'p', 'h1', 1, 0, 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	png := "\x89PNG\r\n\x1a\nfake"
	var calls []string
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/r/files-binary/img/a.png", ""); httpx.DeferWhy(err) != "remote workspace file" {
		t.Errorf("no RemoteCall: %v", err)
	}
	s.RemoteCall = func(_ context.Context, host, method string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
		p, _ := params["path"].(string)
		calls = append(calls, method+" "+p)
		switch p {
		case "/srv/proj/img/a.png":
			return json.RawMessage(`{"b64":"` + base64.StdEncoding.EncodeToString([]byte(png)) + `","size":12,"mtimeMs":1}`), nil
		case "/srv/proj/big.bin":
			return nil, &remotehosts.DaemonError{Code: "EFBIG", Message: "File is 60000000 bytes; exceeds remote read limit of 50331648"}
		case "/srv/proj/dir":
			return nil, &remotehosts.DaemonError{Code: "EISDIR", Message: "EISDIR: illegal operation on a directory, read"}
		}
		return nil, &remotehosts.DaemonError{Code: "ENOENT", Message: "ENOENT: no such file or directory, stat '" + p + "'"}
	}
	w, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/r/files-binary/img/a.png", "")
	if err != nil || w.Code != 200 || w.Body.String() != png || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Content-Length") != "12" || w.Header().Get("Accept-Ranges") != "bytes" {
		t.Errorf("png: %v %d %q %v", err, w.Code, w.Body.String(), w.Header())
	}
	for _, c := range []struct {
		target string
		code   int
		want   string
	}{
		{"/api/workspaces/r/files-binary/gone.png", 404, `{"error":"File not found"}`},
		{"/api/workspaces/r/files-binary/dir", 400, `{"error":"Path is a directory"}`},
		{"/api/workspaces/r/files-binary/big.bin", 500, `{"error":"Failed to get file content: File is 60000000 bytes; exceeds remote read limit of 50331648"}`},
		{"/api/workspaces/r/files-binary/a%2F..%2F..%2Fx.png", 403, `{"error":"Access denied"}`},
		{"/api/workspaces/r/files-binary/%2Fetc%2Fhosts", 404, `{"error":"File not found"}`},
	} {
		if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, c.target, "", c.code)); got != c.want {
			t.Errorf("%s: %s, want %s", c.target, got, c.want)
		}
	}
	// An absolute path is still joined under the workspace, as Node's
	// path.posix.join.
	if got := strings.Join(calls, ","); got != "readFile /srv/proj/img/a.png,readFile /srv/proj/gone.png,readFile /srv/proj/dir,readFile /srv/proj/big.bin,readFile /srv/proj/etc/hosts" {
		t.Errorf("calls %s", got)
	}
	t.Setenv("ALMA_NODE_REMOTE_FILES", "1")
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/r/files-binary/img/a.png", ""); !errors.Is(err, errDefer) {
		t.Errorf("kill switch: %v", err)
	}
}
