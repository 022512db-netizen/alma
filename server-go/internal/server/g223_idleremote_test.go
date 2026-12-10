package server

import (
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// G223: the idle driver's remote block: Node's process.env and scratch
// dir for the ssh Bash, none with stored secrets.
func TestG223IdleRemoteBlock(t *testing.T) {
	dir := t.TempDir()
	db := routetest.DB(t, `CREATE TABLE secrets (name TEXT PRIMARY KEY, encrypted_value TEXT NOT NULL, note TEXT, env TEXT, created_at TEXT, updated_at TEXT)`)
	s := &Server{nodeEnv: []string{"HOME=" + dir, "ALMA_USER_DATA_DIR=" + dir, "ALMA_VERSION=0.0.0", "ALMA_WEB_DIR=" + dir,
		"PATH=/usr/bin", "__CF_USER_TEXT_ENCODING=0x1F5:0x0:0x0"}}
	block := s.idleRemoteBlock(db)
	if r, why := block("", ""); r != nil || why != "" {
		t.Fatalf("no root: %+v %q", r, why)
	}
	if r, why := block("/srv/app", ""); r != nil || why == "" {
		t.Fatalf("no host: %+v %q", r, why)
	}
	r, why := block("/srv/app", "h1")
	if why != "" || r == nil || r.Root != "/srv/app" || r.HostID != "h1" {
		t.Fatalf("%+v %q", r, why)
	}
	if runtime.GOOS == "windows" {
		if r.Bash != nil || slices.Contains(r.Kinds, "Bash") {
			t.Fatalf("windows bash %+v", r)
		}
	} else {
		if r.Bash == nil || r.Bash.ScratchDir != filepath.Join(dir, "scratch") || r.Bash.Env["PATH"] != "/usr/bin" || r.Bash.Env["ALMA_HEADLESS"] != "1" ||
			!slices.Contains(r.Kinds, "KillShell") {
			t.Fatalf("bash %+v", r.Bash)
		}
	}
	if _, err := db.Exec(`INSERT INTO secrets (name, encrypted_value) VALUES ('K', 'x')`); err != nil {
		t.Fatal(err)
	}
	if b, why := s.goRemoteBash(db); b != nil || why != "" {
		t.Fatalf("secrets: %+v %q", b, why)
	}
	s.nodeEnv = append(s.nodeEnv, "ALMA_NODE_REMOTE_BASH=1")
	if b, why := s.goRemoteBash(nil); b != nil || why != "" {
		t.Fatalf("switch: %+v %q", b, why)
	}
	t.Setenv("ALMA_NODE_IDLE_REMOTE", "1")
	if idleRemoteEnabled() {
		t.Fatal("kill switch")
	}
}
