package server

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

// TestG367TeamReadWhy: the why a team read handed to Node carries is the
// view and the role, fixed phrases only.
func TestG367TeamReadWhy(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	ctx := context.Background()
	if _, err := schema.Migrate(ctx, path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := teamhost.EnsureTables(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', '{}', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	s := &Server{db: db}
	fresh := func() { s.Settings = &settings.Service{DB: func() *sql.DB { return db }} }
	fresh()
	check := func(what, want string) {
		t.Helper()
		if got := s.teamReadWhy(ctx, what); got != want {
			t.Fatalf("%s: %q, want %q", what, got, want)
		}
	}
	check("channels", "channels as no team")
	check("../secret name", "other view as no team")
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = '{"team":{"host":{"enabled":true}}}'`); err != nil {
		t.Fatal(err)
	}
	fresh()
	check("messages", "messages as host")
	if _, err := db.Exec(`INSERT INTO team_membership (id, host_url, token, member_id, name, email, avatar, team_name, joined_at)
		VALUES (1, 'https://example.invalid', 'tok', 'mem_1', 'Ben', 'ben@example.invalid', NULL, 'Design', '2026-12-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	check("status", "status as member")
	s.db = nil
	check("search", "search as unknown role")
}
