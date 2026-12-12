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

// TestG378FakeSSH is the ssh the G378 test spawns (this test binary): it
// logs the remote script and answers the git commands the read routes run.
// It does nothing unless G378_FAKE_SSH is set.
func TestG378FakeSSH(t *testing.T) {
	logPath := os.Getenv("G378_FAKE_SSH")
	if logPath == "" {
		t.Skip("the G378 test's fake ssh")
	}
	script := os.Args[len(os.Args)-1]
	f, _ := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	fmt.Fprintln(f, script)
	f.Close()
	switch {
	case strings.Contains(script, "/srv/gone"):
		fmt.Fprint(os.Stderr, "sh: 1: cd: can't cd to /srv/gone\n")
		os.Exit(96)
	case strings.Contains(script, "rev-parse") && strings.Contains(script, "--git-dir"):
		fmt.Print(".git\n")
	case strings.Contains(script, "--porcelain=v2"):
		fmt.Print("# branch.oid 0123\n# branch.head main\n")
	case strings.Contains(script, "refname:short"):
		fmt.Print("*main\x00\x00refs/heads\n")
	default:
		fmt.Fprint(os.Stderr, "fatal: unexpected\n")
		os.Exit(128)
	}
	os.Exit(0)
}

// G378: the read-only git routes of a remote workspace run git on its host
// over ssh in Go, as Node's buildRemoteGitArgs, instead of waking Node.
func TestG378RemoteGit(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "ssh.log")
	t.Setenv("ALMA_NODE_REMOTE_GIT", "")
	db := prCheckoutDB(t)
	if _, err := db.Exec(`CREATE TABLE remote_hosts (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	for _, w := range [][3]string{{"r", "/srv/proj", "h1"}, {"gone", "/srv/gone", "h1"}, {"nohost", "/srv/proj", "h-deleted"}, {"empty", "", "h1"}} {
		if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, remote_host_id, show_in_list, is_worktree, created_at, updated_at) VALUES (?, ?, 'p', ?, 1, 0, 'c', 'u')`, w[0], w[1], w[2]); err != nil {
			t.Fatal(err)
		}
	}
	var hosts []string
	s := &Service{DB: func() *sql.DB { return db }}
	s.RemoteGit = func(hostID, cwd string) (func([]string) (string, []string), error) {
		if hostID != "h1" {
			return nil, errors.New("Remote host not found")
		}
		hosts = append(hosts, hostID+"|"+cwd)
		return func(args []string) (string, []string) {
			q := make([]string, len(args))
			for i, a := range args {
				q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
			}
			script := "cd '" + cwd + "' || exit 96; exec git " + strings.Join(q, " ")
			return os.Args[0], []string{"-test.run=^TestG378FakeSSH$", "u@h.example.invalid", "sh -c '" + strings.ReplaceAll(script, "'", `'\''`) + "'"}
		}, nil
	}
	t.Setenv("G378_FAKE_SSH", logPath)
	r := router.New("")
	s.Register(r)
	o := routetest.Obj(t, r, http.MethodGet, "/api/workspaces/r/git/status", "", 200)
	if got := jsonx.MarshalString(o); got != `{"isGitRepo":true,"branch":"main","upstream":null,"ahead":0,"behind":0,"staged":[],"unstaged":[],"conflicted":[]}` {
		t.Errorf("status %s", got)
	}
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/workspaces/r/git/is-repo", "", 200)); got != `{"isGitRepo":true}` {
		t.Errorf("is-repo %s", got)
	}
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/workspaces/r/git/branches", "", 200)); got != `{"branches":[{"name":"main","current":true,"remote":false}]}` {
		t.Errorf("branches %s", got)
	}
	// The remote folder is gone: the cd fails on the host (exit 96).
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/workspaces/gone/git/status", "", 200)); !strings.Contains(got, `"isGitRepo":false`) {
		t.Errorf("gone status %s", got)
	}
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/workspaces/gone/git/branches", "", 500)); got != `{"error":"Failed to get git branches: sh: 1: cd: can't cd to /srv/gone"}` {
		t.Errorf("gone branches %s", got)
	}
	b, _ := os.ReadFile(logPath)
	if want := `sh -c 'cd '\''/srv/proj'\'' || exit 96; exec git '\''rev-parse'\'' '\''--git-dir'\'''`; !strings.Contains(string(b), want+"\n") {
		t.Errorf("ssh log %q", b)
	}

	// Routes that touch the files without a host daemon (G390), a deleted
	// host, an empty path and the kill switch stay Node's.
	for _, c := range []struct{ method, target, why string }{
		{http.MethodPost, "/api/workspaces/r/git/init", "remote workspace file"},
		{http.MethodGet, "/api/workspaces/nohost/git/status", "remote workspace host"},
		{http.MethodGet, "/api/workspaces/empty/git/status", "remote workspace git"},
	} {
		_, err := routetest.Do(t, r, c.method, c.target, "")
		if !errors.Is(err, errDefer) || httpx.DeferWhy(err) != c.why {
			t.Errorf("%s: %v (%q), want a defer %q", c.target, err, httpx.DeferWhy(err), c.why)
		}
	}
	t.Setenv("ALMA_NODE_REMOTE_GIT", "1")
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/r/git/status", ""); !errors.Is(err, errDefer) {
		t.Errorf("kill switch: %v", err)
	}
}
