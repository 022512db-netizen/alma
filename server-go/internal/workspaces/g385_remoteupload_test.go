package workspaces

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/remotehosts"
	"github.com/yetone/alma/server-go/internal/router"
)

// G385: an upload to a remote workspace is its host daemon's writeFile,
// with unique=1 finding the free name through the daemon's stat.
func TestG385RemoteUpload(t *testing.T) {
	t.Setenv("ALMA_NODE_REMOTE_FILES", "")
	db := sessionDB(t)
	if _, err := db.Exec(`INSERT INTO workspaces ("id", "path", "name", "remote_host_id", "created_at", "updated_at") VALUES ('w2', '/srv/x', 'x', 'h1', '', '')`); err != nil {
		t.Fatal(err)
	}
	var calls []string
	s := &Service{DB: func() *sql.DB { return db }}
	s.RemoteCall = func(_ context.Context, host, method string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		p, _ := params["path"].(string)
		calls = append(calls, host+" "+method+" "+p)
		switch {
		case method == "stat" && (p == "/srv/x/d/a.txt" || p == "/srv/x/d/a 2.txt"):
			return json.RawMessage(`{"type":"file"}`), nil
		case method == "stat":
			return nil, &remotehosts.DaemonError{Code: "ENOENT", Message: "ENOENT"}
		case strings.HasSuffix(p, "ro.txt"):
			return nil, &remotehosts.DaemonError{Code: "EACCES", Message: "EACCES: permission denied"}
		}
		if params["b64"] != "aGk=" || params["mkdirp"] != true {
			t.Errorf("params %v", params)
		}
		return json.RawMessage(`{}`), nil
	}
	reg := router.New("")
	s.Register(reg)
	for _, c := range []struct {
		target string
		code   int
		want   string
	}{
		{"/api/workspaces/w2/files-upload?path=d/a.txt", 200, `{"success":true,"path":"d/a.txt","bytes":2}`},
		{"/api/workspaces/w2/files-upload?path=d/a.txt&unique=1", 200, `{"success":true,"path":"d/a 3.txt","bytes":2}`},
		{"/api/workspaces/w2/files-upload?path=..%2Fy", 403, `{"error":"Access denied: path traversal detected"}`},
		{"/api/workspaces/w2/files-upload?path=ro.txt", 500, `{"error":"Failed to upload file: EACCES: permission denied"}`},
	} {
		req := httptest.NewRequest("POST", c.target, strings.NewReader("hi"))
		req.Header.Set("Content-Type", "application/octet-stream")
		rec := httptest.NewRecorder()
		if err := reg.Lookup(req).Handler(rec, req, []byte("hi"), false); err != nil {
			t.Fatal(c.target, err)
		}
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != c.code || got != c.want {
			t.Errorf("%s: %d %s, want %d %s", c.target, rec.Code, got, c.code, c.want)
		}
	}
	want := "h1 writeFile /srv/x/d/a.txt,h1 stat /srv/x/d/a.txt,h1 stat /srv/x/d/a 2.txt,h1 stat /srv/x/d/a 3.txt,h1 writeFile /srv/x/d/a 3.txt,h1 writeFile /srv/x/ro.txt"
	if got := strings.Join(calls, ","); got != want {
		t.Errorf("calls %s\nwant  %s", got, want)
	}
}
