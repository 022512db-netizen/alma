package workspaces

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG386FakeSSH is the ssh the G386 test spawns (this test binary): it
// logs the remote script; a push is rejected, everything else succeeds.
// It does nothing unless G386_FAKE_SSH is set.
func TestG386FakeSSH(t *testing.T) {
	logPath := os.Getenv("G386_FAKE_SSH")
	if logPath == "" {
		t.Skip("the G386 test's fake ssh")
	}
	script := os.Args[len(os.Args)-1]
	f, _ := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	fmt.Fprintln(f, script)
	f.Close()
	if strings.Contains(script, "push") {
		fmt.Fprint(os.Stderr, "error: failed to push some refs\n")
		os.Exit(1)
	}
	os.Exit(0)
}

// G386: the git routes that change only the repository (stage, unstage,
// discard, commit, branches, push, pull, fetch, stash) run on a remote
// workspace's host over ssh in Go, as the G378 reads do.
func TestG386RemoteGitWrites(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "ssh.log")
	t.Setenv("ALMA_NODE_REMOTE_GIT", "")
	db := prCheckoutDB(t)
	if _, err := db.Exec(`CREATE TABLE remote_hosts (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES ('r', '/srv/proj', 'p', 'h1', 1, 0, 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: func() *sql.DB { return db }}
	s.RemoteGit = func(hostID, cwd string) (func([]string) (string, []string), error) {
		return func(args []string) (string, []string) {
			script := "cd " + cwd + " && git " + strings.Join(args, " ")
			return os.Args[0], []string{"-test.run=^TestG386FakeSSH$", "u@h.example.invalid", script}
		}, nil
	}
	t.Setenv("G386_FAKE_SSH", logPath)
	r := router.New("")
	s.Register(r)
	for _, c := range []struct{ target, body string }{
		{"/api/workspaces/r/git/stage", `{"paths":["a.go","b c.go"]}`},
		{"/api/workspaces/r/git/stage-all", ``},
		{"/api/workspaces/r/git/discard", `{"paths":["a.go"]}`},
		{"/api/workspaces/r/git/checkout", `{"branch":"dev"}`},
		{"/api/workspaces/r/git/stash/drop", `{"index":0}`},
	} {
		if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodPost, c.target, c.body, 200)); got != `{"success":true}` {
			t.Errorf("%s: %s", c.target, got)
		}
	}
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodPost, "/api/workspaces/r/git/push", `{}`, 500)); !strings.Contains(got, "failed to push some refs") {
		t.Errorf("push %s", got)
	}
	b, _ := os.ReadFile(logPath)
	for _, want := range []string{"cd /srv/proj && git add -- a.go b c.go\n", "cd /srv/proj && git add -A\n", "cd /srv/proj && git checkout -- a.go\n", "cd /srv/proj && git checkout dev\n", "stash drop"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("ssh log %q lacks %q", b, want)
		}
	}
	// init writes .gitignore in the folder: still Node's.
	if _, err := routetest.Do(t, r, http.MethodPost, "/api/workspaces/r/git/init", ""); !errors.Is(err, errDefer) {
		t.Errorf("init: %v", err)
	}
	t.Setenv("ALMA_NODE_REMOTE_GIT", "1")
	if _, err := routetest.Do(t, r, http.MethodPost, "/api/workspaces/r/git/stage-all", ""); httpx.DeferWhy(err) != "remote workspace git" {
		t.Errorf("kill switch: %v", err)
	}
}
