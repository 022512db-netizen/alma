package workspaces

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG391FakeSSH is the ssh the G391 test spawns (this test binary): it
// logs the remote script and lists two worktrees. It does nothing unless
// G391_FAKE_SSH is set.
func TestG391FakeSSH(t *testing.T) {
	logPath := os.Getenv("G391_FAKE_SSH")
	if logPath == "" {
		t.Skip("the G391 test's fake ssh")
	}
	script := os.Args[len(os.Args)-1]
	f, _ := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	fmt.Fprintln(f, script)
	f.Close()
	if strings.Contains(script, "worktree list --porcelain") {
		fmt.Print("worktree /srv/proj\nHEAD aaa\nbranch refs/heads/main\n\nworktree /srv/feat\nHEAD bbb\nbranch refs/heads/feat\n\n")
	}
	os.Exit(0)
}

// G391: a remote workspace's worktrees are listed and removed in Go, git
// over ssh.
func TestG391RemoteWorktrees(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "ssh.log")
	t.Setenv("ALMA_NODE_REMOTE_GIT", "")
	db := prCheckoutDB(t)
	for _, q := range []string{
		`CREATE TABLE remote_hosts (id TEXT PRIMARY KEY)`,
		`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, workspace_id TEXT, artifact_workspace_id TEXT)`,
		`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES ('r', '/srv/proj', 'p', 'h1', 1, 0, 'c', 'u')`,
		`INSERT INTO workspaces (id, path, name, remote_host_id, parent_workspace_id, show_in_list, is_worktree, created_at, updated_at) VALUES ('wt', '/srv/feat', 'p (feat)', 'h1', 'r', 1, 1, 'c', 'u')`,
		`INSERT INTO chat_threads (id, workspace_id) VALUES ('t1', 'wt')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: func() *sql.DB { return db }}
	s.RemoteGit = func(hostID, cwd string) (func([]string) (string, []string), error) {
		return func(args []string) (string, []string) {
			return os.Args[0], []string{"-test.run=^TestG391FakeSSH$", "u@h.example.invalid", "cd " + cwd + " && git " + strings.Join(args, " ")}
		}, nil
	}
	t.Setenv("G391_FAKE_SSH", logPath)
	r := router.New("")
	s.Register(r)
	const target = "/api/workspaces/r/git/worktrees"
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, target, "", 200)); got != `{"worktrees":[{"path":"/srv/proj","head":"aaa","branch":"main","isMain":true,"isLocked":false},{"path":"/srv/feat","head":"bbb","branch":"feat","isMain":false,"isLocked":false}]}` {
		t.Errorf("list %s", got)
	}
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodDelete, target, `{"worktreePath":"/srv/feat","force":true}`, 200)); got != `{"success":true}` {
		t.Errorf("delete %s", got)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM workspaces WHERE id = 'wt'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("worktree row left: %d %v", n, err)
	}
	var ws sql.NullString
	if err := db.QueryRow(`SELECT workspace_id FROM chat_threads WHERE id = 't1'`).Scan(&ws); err != nil || ws.Valid {
		t.Errorf("thread still on the worktree: %v %v", ws, err)
	}
	b, _ := os.ReadFile(logPath)
	for _, want := range []string{"cd /srv/proj && git worktree remove --force /srv/feat\n", "cd /srv/proj && git worktree prune\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("ssh log %q lacks %q", b, want)
		}
	}
}
