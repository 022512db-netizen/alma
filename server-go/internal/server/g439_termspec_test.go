package server

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G439: path.win32's isAbsolute and extname, as resolveTerminalShell uses them.
func TestG439Win32PathParts(t *testing.T) {
	for p, want := range map[string]bool{
		`C:\x`: true, `c:/x`: true, `\x`: true, `/x`: true, `\\srv\share`: true,
		`C:x`: false, `C:`: false, `x\y`: false, `pwsh`: false, ``: false,
	} {
		if win32IsAbs(p) != want {
			t.Errorf("isAbsolute(%q) != %v", p, want)
		}
	}
	for p, want := range map[string]string{
		"pwsh": "", "pwsh.exe": ".exe", `C:\a.b\pwsh`: "", `C:\a\x.CMD`: ".CMD", ".bashrc": "",
		"a.": ".", "..": "", `x.y\`: ".y", "C:.x": "", "C:a.x": ".x",
	} {
		if got := win32Extname(p); got != want {
			t.Errorf("extname(%q) = %q, want %q", p, got, want)
		}
	}
}

// G439: a spec Go leaves to Node says why, for the wake.
func TestG439TermSpecWhy(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_LAZY_TERMSPEC", "")
	t.Setenv("ALMA_NODE_WIN_SHELL", "")
	ctx := context.Background()
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true})}
	if o, why := s.termSpecIdle(ctx, "create", "w1", nil); o != nil || why != "no database" {
		t.Fatalf("no db: %v %q", o, why)
	}
	dbPath := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(ctx, dbPath); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	mustExec(t, db, `INSERT INTO workspaces (id, path, name, remote_host_id, created_at, updated_at) VALUES ('w2', '/remote', 'r', 'h1', 'x', 'x')`)
	s.db = db
	for _, c := range []struct {
		kind     string
		wid, tid any
		why      string
	}{
		{"create", "w2", nil, "remote workspace"},
		{"create", 7.0, nil, "workspace id"},
		{"exec", nil, 7.0, "thread id"},
	} {
		if o, why := s.termSpecIdle(ctx, c.kind, c.wid, c.tid); o != nil || why != c.why {
			t.Errorf("%v: %v %q, want %q", c, o, why, c.why)
		}
	}
	if o, why := s.termSpecIdle(ctx, "create", "nope", nil); o == nil || why != "" || o.Val("notFound") != true {
		t.Errorf("not found: %v %q", o, why)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_TERMSPEC", "1")
	if o, why := s.termSpecIdle(ctx, "create", "w2", nil); o != nil || why != "" {
		t.Errorf("switched off: %v %q", o, why)
	}
}
