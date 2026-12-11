package server

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/settings"
)

// TestG330SendModelFill: a send's model is the frame's, else the thread's,
// else chat.defaultModel; an unprefixed one names the first provider that
// lists it, and stays as it is when none does.
func TestG330SendModelFill(t *testing.T) {
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT, model TEXT);
CREATE TABLE providers (id TEXT PRIMARY KEY, enabled INTEGER, api_key TEXT, models TEXT, available_models TEXT);
CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL);
INSERT INTO chat_threads VALUES ('picked', 't', 'p1:m1'), ('bare', 't', 'm2'), ('none', 't', NULL), ('empty', 't', ''), ('lost', 't', 'zz');
INSERT INTO providers VALUES ('off', 0, 'k', '["m2"]', '[]'), ('p2', 1, 'k', '["m2"]', '[]');
INSERT INTO app_settings VALUES ('default', '{"chat":{"defaultModel":"p3:d"}}');`)
	s := &Server{db: db}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	ctx := context.Background()
	for _, c := range []struct {
		thread string
		model  any
		want   string
		ok     bool
	}{
		{"picked", nil, "p1:m1", true},
		{"picked", "", "p1:m1", true},
		{"picked", "m2", "p2:m2", true},
		{"bare", nil, "p2:m2", true},
		{"none", nil, "p3:d", true},
		{"empty", nil, "p3:d", true},
		{"missing", nil, "p3:d", true},
		{"lost", nil, "zz", true},
		{"picked", 7.0, "", false},
	} {
		got, ok := s.sendModelFill(ctx, c.thread, c.model)
		if got != c.want || ok != c.ok {
			t.Errorf("%s %v: %q %v, want %q %v", c.thread, c.model, got, ok, c.want, c.ok)
		}
	}
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = '{"chat":{}}'`); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.sendModelFill(ctx, "none", nil); ok {
		t.Errorf("no default: %q", got)
	}
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = 'not json'`); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.sendModelFill(ctx, "none", nil); ok {
		t.Errorf("unreadable settings: %q", got)
	}
}
