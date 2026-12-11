package workspaces

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G381: /ws/workspace/:id of a remote workspace sends its host daemon's
// tree, on connect and on set_show_hidden_files, with no local watcher,
// instead of handing the socket to Node.
func TestG381RemoteWorkspaceSocket(t *testing.T) {
	t.Setenv("ALMA_NODE_REMOTE_TREE", "")
	t.Setenv("ALMA_NO_WS_TREE_DEDUP", "")
	db := prCheckoutDB(t)
	for _, w := range [][3]string{{"r", "/srv/proj", "h1"}, {"empty", "", "h1"}} {
		if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES (?, ?, 'p', ?, 1, 0, 'c', 'u')`, w[0], w[1], w[2]); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var calls []string
	fail := false
	s := &Service{DB: func() *sql.DB { return db }}
	s.RemoteTree = func(_ context.Context, host, p string, hidden bool) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, host+"|"+p+"|"+map[bool]string{true: "hidden", false: "-"}[hidden])
		if fail {
			return nil, errors.New("Remote daemon is not running")
		}
		if hidden {
			return jsonx.Parse([]byte(`[{"name":".env","path":".env","type":"file","size":3},{"name":"a.go","path":"a.go","type":"file","size":1}]`))
		}
		return jsonx.Parse([]byte(`[{"name":"a.go","path":"a.go","type":"file","size":1}]`))
	}
	fellBack := 0
	srv := httptest.NewServer(s.WorkspaceSocket(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fellBack++
		w.WriteHeader(http.StatusTeapot)
	})))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dial := func(id string) (*websocket.Conn, error) {
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+WorkspaceWSPrefix+id, nil)
		return c, err
	}
	c, err := dial("r")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	read := func() string {
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read(); got != `{"type":"file_tree_sync","files":[{"name":"a.go","path":"a.go","type":"file","size":1}]}` {
		t.Errorf("first tree %s", got)
	}
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"set_show_hidden_files","showHiddenFiles":true}`)); err != nil {
		t.Fatal(err)
	}
	if got := read(); !strings.HasPrefix(got, `{"type":"file_tree_sync","files":[{"name":".env"`) {
		t.Errorf("hidden tree %s", got)
	}
	// A failed build sends nothing; the next good one does.
	mu.Lock()
	fail = true
	mu.Unlock()
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"set_show_hidden_files","showHiddenFiles":false}`))
	mu.Lock()
	fail = false
	mu.Unlock()
	c.Write(ctx, websocket.MessageText, []byte(`{"type":"set_show_hidden_files","showHiddenFiles":false}`))
	if got := read(); got != `{"type":"file_tree_sync","files":[{"name":"a.go","path":"a.go","type":"file","size":1}]}` {
		t.Errorf("tree after a failure %s", got)
	}
	mu.Lock()
	if n := len(calls); n < 3 || calls[0] != "h1|/srv/proj|-" || calls[1] != "h1|/srv/proj|hidden" {
		t.Errorf("calls %v", calls)
	}
	mu.Unlock()
	if Watcher.Watching("r") {
		t.Error("a remote workspace is watched locally")
	}

	// An empty path, the kill switch and no daemons stay Node's.
	if _, err := dial("empty"); err == nil || fellBack != 1 {
		t.Errorf("empty path: %v, fell back %d", err, fellBack)
	}
	t.Setenv("ALMA_NODE_REMOTE_TREE", "1")
	if _, err := dial("r"); err == nil || fellBack != 2 {
		t.Errorf("kill switch: %v, fell back %d", err, fellBack)
	}
	t.Setenv("ALMA_NODE_REMOTE_TREE", "")
	s.RemoteTree = nil
	if _, err := dial("r"); err == nil || fellBack != 3 {
		t.Errorf("no daemons: %v, fell back %d", err, fellBack)
	}
}
