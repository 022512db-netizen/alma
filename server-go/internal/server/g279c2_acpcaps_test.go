package server

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/modelcaps"
	"github.com/yetone/alma/server-go/internal/store"
)

func g279c2Obj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

// TestG279c2AcpCaps: withAcpContextWindow — the window an agent reported
// over the declared one, the user's override over both, Claude Code's
// long-context marker, and the capabilities left alone when nothing differs.
func TestG279c2AcpCaps(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	s := &Server{cfg: Config{DataDir: dir}}
	ctx := context.Background()
	row := g279c2Obj(t, `{"id":"a","type":"acp","acpCommand":"codex-acp"}`)
	caps := g279c2Obj(t, `{"contextWindow":100000,"maxOutputTokens":8000}`)
	win := func(c *jsonx.Object) any { return c.Val("contextWindow") }

	if c, why := s.acpCaps(ctx, row, nil, "a", "x", caps); why != "" || c != caps {
		t.Fatalf("declared: %v %q", c, why)
	}
	if err := os.WriteFile(filepath.Join(dir, acpsession.ReportedWindowsFile), []byte(`{"a:x":{"window":272000}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, why := s.acpCaps(ctx, row, nil, "a", "x", caps)
	if why != "" || win(c) != 272000.0 || c.Val("maxOutputTokens") != 8000.0 || win(caps) != 100000.0 {
		t.Fatalf("reported: %v %q", c, why)
	}
	stored := g279c2Obj(t, `{"id":"x","capabilityOverrides":{"contextWindow":64000}}`)
	if c, _ := s.acpCaps(ctx, row, stored, "a", "x", caps); win(c) != 64000.0 {
		t.Fatalf("override: %v", c)
	}
	if _, why := s.acpCaps(ctx, row, g279c2Obj(t, `{"capabilityOverrides":{"contextWindow":"big"}}`), "a", "x", caps); why == "" {
		t.Fatal("a window that is not a number")
	}
	cc := g279c2Obj(t, `{"id":"c","type":"acp","acpCommand":"claude-code-acp"}`)
	if c, _ := s.acpCaps(ctx, cc, g279c2Obj(t, `{"id":"opus[1m]"}`), "c", "opus[1m]", caps); win(c) != float64(acpsession.LongContextWindow) {
		t.Fatalf("long context: %v", c)
	}
}

// TestG279c2AcpCapsByName (Discord: Kotori0629): a Claude Code `haiku` row
// stored with Haiku 4.5's 200K, whose current name says Haiku 5.5 (1M), is
// measured at 1M until the agent reports; another agent keeps the stored one.
func TestG279c2AcpCapsByName(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	for _, q := range []string{
		`CREATE TABLE model_capabilities_cache (id TEXT PRIMARY KEY, capabilities TEXT NOT NULL, fetched_at TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`INSERT INTO model_capabilities_cache VALUES ('claude-haiku-4-5', '{"contextWindow":200000}', '` + now + `', '', '')`,
		`INSERT INTO model_capabilities_cache VALUES ('claude-haiku-5-5', '{"contextWindow":1000000}', '` + now + `', '', '')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	caps := &modelcaps.Catalog{DB: func() *sql.DB { return db }, Fetch: func(context.Context, string, [][2]string) (any, error) {
		return nil, errors.New("offline")
	}}
	ctx := context.Background()
	caps.Ensure(ctx)
	s := &Server{cfg: Config{DataDir: dir}, Caps: caps}
	declared := g279c2Obj(t, `{"contextWindow":200000}`)
	stored := g279c2Obj(t, `{"id":"haiku","name":"Haiku 5.5","description":"Fastest for quick answers"}`)
	win := func(c *jsonx.Object) any { return c.Val("contextWindow") }

	cc := g279c2Obj(t, `{"id":"c","type":"acp","acpCommand":"claude-code-acp"}`)
	if c, why := s.acpCaps(ctx, cc, stored, "c", "haiku", declared); why != "" || win(c) != 1000000.0 {
		t.Fatalf("by name: %v %q", c, why)
	}
	if err := os.WriteFile(filepath.Join(dir, acpsession.ReportedWindowsFile), []byte(`{"c:haiku":{"window":200000}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.acpCaps(ctx, cc, stored, "c", "haiku", declared); win(c) != 200000.0 {
		t.Fatalf("reported wins: %v", c)
	}
	cx := g279c2Obj(t, `{"id":"x","type":"acp","acpCommand":"codex-acp"}`)
	if c, _ := s.acpCaps(ctx, cx, stored, "x", "haiku", declared); win(c) != 200000.0 {
		t.Fatalf("another agent: %v", c)
	}
}
