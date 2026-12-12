package server

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

// TestG424TeamIdleMiss: a status read given to Node with no team names the
// idle step Go could not take.
func TestG424TeamIdleMiss(t *testing.T) {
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
	s := &Server{db: db, Child: nodechild.New(nodechild.Config{Lazy: true})}
	set := func(js string) {
		t.Helper()
		if _, err := db.Exec(`UPDATE app_settings SET settings_data = ?`, js); err != nil {
			t.Fatal(err)
		}
		s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	}
	check := func(what, want string) {
		t.Helper()
		if got := s.teamReadWhy(ctx, what); got != want {
			t.Fatalf("%s: %q, want %q", what, got, want)
		}
	}
	host := `"team":{"host":{"name":"Ben","email":"ben@example.invalid"`
	set(`{` + host + `}}}`)
	check("status", "status as no team")
	if o, ok := s.teamReadIdle(ctx, "status"); !ok || o == nil {
		t.Fatal("the idle status read should answer")
	}
	set(`{` + host + `,"port":"8080"}}}`)
	check("status", "status as no team (host settings: port)")
	check("channels", "channels as no team")
	set(`{` + host + `}},"mobileRelay":{"registrationKey":"a.!!secret!!"}}`)
	check("status", "status as no team (relay sign-in)")
	set(`{` + host + `}}}`)
	if _, err := db.Exec(`DROP TABLE team_channels`); err != nil {
		t.Fatal(err)
	}
	check("status", "status as no team (team tables)")
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMSTATUS", "1")
	check("status", "status as no team (status off)")
	s.Child.Demand("test")
	check("status", "status as no team (Node not idle)")
}
