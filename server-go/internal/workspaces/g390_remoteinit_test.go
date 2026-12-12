package workspaces

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/remotehosts"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG390FakeSSH is the ssh the G390 test spawns (this test binary): it
// logs the remote script. It does nothing unless G390_FAKE_SSH is set.
func TestG390FakeSSH(t *testing.T) {
	logPath := os.Getenv("G390_FAKE_SSH")
	if logPath == "" {
		t.Skip("the G390 test's fake ssh")
	}
	f, _ := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	fmt.Fprintln(f, os.Args[len(os.Args)-1])
	f.Close()
	os.Exit(0)
}

// G390: git init on a remote workspace runs over ssh and writes its
// .gitignore on the host, not on the local disk.
func TestG390RemoteInit(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "ssh.log")
	t.Setenv("ALMA_NODE_REMOTE_GIT", "")
	t.Setenv("ALMA_NODE_REMOTE_FILES", "")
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
			return os.Args[0], []string{"-test.run=^TestG390FakeSSH$", "u@h.example.invalid", "cd " + cwd + " && git " + strings.Join(args, " ")}
		}, nil
	}
	files := map[string]string{}
	s.RemoteCall = func(_ context.Context, host, method string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		p, _ := params["path"].(string)
		if method == "writeFile" {
			b, _ := base64.StdEncoding.DecodeString(params["b64"].(string))
			files[p] = string(b)
			return json.RawMessage(`{}`), nil
		}
		c, ok := files[p]
		if !ok {
			return nil, &remotehosts.DaemonError{Code: "ENOENT", Message: "ENOENT: no such file or directory"}
		}
		if method == "readFile" {
			return json.RawMessage(`{"b64":"` + base64.StdEncoding.EncodeToString([]byte(c)) + `"}`), nil
		}
		return json.RawMessage(`{"type":"file"}`), nil
	}
	t.Setenv("G390_FAKE_SSH", logPath)
	r := router.New("")
	s.Register(r)
	if got := jsonx.MarshalString(routetest.Obj(t, r, http.MethodPost, "/api/workspaces/r/git/init", `{}`, 200)); got != `{"success":true}` {
		t.Errorf("init %s", got)
	}
	if files["/srv/proj/.gitignore"] != defaultGitignore {
		t.Errorf("new .gitignore %q", files["/srv/proj/.gitignore"])
	}
	// An existing one is backfilled, not replaced.
	files["/srv/proj/.gitignore"] = "build/\n"
	routetest.Obj(t, r, http.MethodPost, "/api/workspaces/r/git/init", `{}`, 200)
	if got := files["/srv/proj/.gitignore"]; !strings.HasPrefix(got, "build/\n") || !strings.Contains(got, "# Added by Alma") {
		t.Errorf("backfilled .gitignore %q", got)
	}
	if b, _ := os.ReadFile(logPath); strings.Count(string(b), "cd /srv/proj && git init\n") != 2 {
		t.Errorf("ssh log %q", b)
	}
	if len(files) != 1 {
		t.Errorf("files %v", files)
	}
}
