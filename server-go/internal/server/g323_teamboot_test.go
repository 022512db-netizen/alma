package server

import (
	"context"
	"database/sql"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/teamhost"
	"github.com/yetone/alma/server-go/internal/teammember"
)

// G323: a member's GET /api/team/status that comes while the launch's
// lazyBoot runs waits for the boot's watcher instead of waking Node.
func TestG323TeamReadWaitsForBoot(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := teamhost.EnsureTables(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO team_membership (id, host_url, token, member_id, name, email, avatar, team_name, joined_at)
		VALUES (1, 'https://team.example.invalid', 'tok', 'mem_1', 'Ben', 'ben@example.invalid', NULL, 'Design', '2026-12-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', '{"team":{"host":{"name":"Ann"}}}', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	ctx := context.Background()

	s.Booting()
	done := make(chan *jsonx.Object, 1)
	go func() {
		o, err := s.teamRead(ctx, "status", nil)
		if err != nil {
			t.Error(err)
		}
		done <- o
	}()
	time.Sleep(150 * time.Millisecond)
	select {
	case o := <-done:
		t.Fatalf("answered before the boot ended: %v", o)
	default:
	}
	// The boot: teamMemberIdle stores the watcher, then the mark clears.
	s.teamWatcher.Store(teammember.New(teammember.Config{DB: s.DB, HTTP: func(string) *http.Client { return http.DefaultClient }}))
	s.bootPending.Store(false)
	select {
	case o := <-done:
		if o == nil || o.Val("member") != true {
			t.Fatalf("status %s", jsonx.MarshalString(o))
		}
		if got := jsonx.MarshalString(o.Val("client")); got != `{"joined":true,"hostUrl":"https://team.example.invalid","memberId":"mem_1","name":"Ben","email":"ben@example.invalid","avatar":null,"teamName":"Design","state":"connecting","lastError":null}` {
			t.Fatalf("client %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting")
	}
	if !s.nodeIdle() || s.Child.WakeReason() != "" {
		t.Fatalf("Node: idle %v, reason %q", s.nodeIdle(), s.Child.WakeReason())
	}
}
