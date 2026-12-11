package workspaces

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G377: git on a workspace whose folder is gone answers in Go as Node does
// (its spawn fails with ENOENT), instead of waking Node for every poll.
func TestG377GitGoneDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("ALMA_NODE_GIT_GONE_DIR", "")
	root := t.TempDir()
	gone := filepath.Join(root, "deleted-project")
	file := filepath.Join(root, "a-file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db := prCheckoutDB(t)
	if _, err := db.Exec(`CREATE TABLE remote_hosts (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	for id, p := range map[string]string{"g": gone, "f": file, "rel": "deleted-project"} {
		if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, show_in_list, is_worktree, created_at, updated_at) VALUES (?, ?, 'p', 1, 0, 'c', 'u')`, id, p); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	const enoent = "spawn git ENOENT"
	for _, c := range []struct {
		method, path, body string
		status             int
		want               string
	}{
		{http.MethodGet, "git/status", "", 200, `{"isGitRepo":false,"branch":null,"upstream":null,"ahead":0,"behind":0,"staged":[],"unstaged":[],"conflicted":[]}`},
		{http.MethodGet, "git/status?fetch=true", "", 200, `{"isGitRepo":false,"branch":null,"upstream":null,"ahead":0,"behind":0,"staged":[],"unstaged":[],"conflicted":[]}`},
		{http.MethodGet, "git/is-repo", "", 200, `{"isGitRepo":false}`},
		{http.MethodGet, "git/branches", "", 500, `{"error":"Failed to get git branches: ` + enoent + `"}`},
		{http.MethodPost, "git/init", "", 500, `{"error":"Failed to initialize git repo: ` + enoent + `"}`},
	} {
		o := routetest.Obj(t, r, c.method, "/api/workspaces/g/"+c.path, c.body, c.status)
		if got := jsonx.MarshalString(o); got != c.want {
			t.Errorf("%s: %s, want %s", c.path, got, c.want)
		}
	}
	if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folder was made: %v", err)
	}

	// A file, a relative path, or the kill switch: Node's own answer.
	for _, id := range []string{"f", "rel"} {
		if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/"+id+"/git/status", ""); !errors.Is(err, errDefer) {
			t.Errorf("%s: %v, want a defer", id, err)
		}
	}
	t.Setenv("ALMA_NODE_GIT_GONE_DIR", "1")
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/workspaces/g/git/status", ""); !errors.Is(err, errDefer) {
		t.Errorf("kill switch: %v, want a defer", err)
	}
}
