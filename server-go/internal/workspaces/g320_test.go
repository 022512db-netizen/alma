package workspaces

import (
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G320: path.basename per OS for the PR worktree's folder name.
func TestG320NodeBasename(t *testing.T) {
	cases := map[string]string{"/a/b/": "b", "/": "", "": "", "a": "a"}
	if runtime.GOOS == "windows" {
		cases = map[string]string{
			`C:\a\b\`: "b", `C:\`: "", `C:`: "", `c:/x/proj`: "proj",
			`\\srv\share`: "share", `\\srv\share\p`: "p", `1:\a`: "a", "": "",
		}
	}
	for in, want := range cases {
		if got := nodeBasename(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// G320: POST .../github/pr/:number/checkout answers in Go on every OS
// (mode local: gh pr view, then gh pr checkout in the project).
func TestG320CheckoutRoute(t *testing.T) {
	if _, set := os.LookupEnv("NoDefaultCurrentDirectoryInExePath"); set {
		t.Skip("cwd search turned off")
	}
	bin, wsDir := t.TempDir(), t.TempDir()
	ghExe := g309Tool(t, bin, "gh")
	logPath := filepath.Join(t.TempDir(), "calls")
	t.Setenv("ALMA_G309_FAKE", logPath)
	t.Setenv("PATH", bin)
	t.Setenv("ALMA_NODE_WIN_GH", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	db := prCheckoutDB(t)
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, show_in_list, is_worktree, created_at, updated_at) VALUES ('w', ?, 'P', 1, 0, 'c', 'u')`, wsDir); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	o := routetest.Obj(t, r, http.MethodPost, "/api/workspaces/w/github/pr/7/checkout", `{"mode":"local"}`, 200)
	if got := jsonx.MarshalString(o); got != `{"workspaceId":"w"}` {
		t.Fatal(got)
	}
	b, _ := os.ReadFile(logPath)
	got := string(b)
	for _, call := range []string{"pr view 7 --json " + prFields, "pr checkout 7"} {
		if !strings.Contains(got, "|"+ghExe+"|"+call+"\n") {
			t.Fatalf("calls %q", got)
		}
	}
}

// G320: on Windows "This PC" (the drives list) is refused as Node refuses
// it, after the remote host check; elsewhere it is an ordinary name.
func TestG320ThisPC(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	db := prCheckoutDB(t)
	if _, err := db.Exec(`CREATE TABLE remote_hosts (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)
	o := routetest.Obj(t, r, http.MethodPost, "/api/workspaces", `{"path":"This PC","name":"x"}`, 400)
	if got := jsonx.MarshalString(o); got != `{"error":"Choose a drive or a folder in it."}` {
		t.Fatal(got)
	}
	o = routetest.Obj(t, r, http.MethodPost, "/api/workspaces", `{"path":"This PC","name":"x","remoteHostId":"nope"}`, 400)
	if got := jsonx.MarshalString(o); got != `{"error":"Unknown remote host"}` {
		t.Fatal(got)
	}
}
