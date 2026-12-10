package server

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/teamhost"
	"github.com/yetone/alma/server-go/internal/teammember"
)

// G226: an idle member's team reads, answered in Go.
func TestG226TeamMemberReads(t *testing.T) {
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
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/team/channels" || r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"channels":[]}`))
	}))
	defer host.Close()
	if _, err := db.Exec(`INSERT INTO team_membership (id, host_url, token, member_id, name, email, avatar, team_name, joined_at)
		VALUES (1, ?, 'tok', 'mem_1', 'Ben', 'ben@example.invalid', NULL, 'Design', '2026-12-01T00:00:00.000Z')`, host.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', '{"team":{"host":{"name":"Ann","email":"ann@example.invalid"}}}', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	ctx := context.Background()

	// No watcher (G47 off): Node's.
	if _, ok := s.teamMemberRead(ctx, "status"); ok {
		t.Fatal("answered without a watcher")
	}
	s.teamWatcher.Store(teammember.New(teammember.Config{DB: s.DB, HTTP: func(string) *http.Client { return host.Client() }}))

	o, ok := s.teamMemberRead(ctx, "status")
	if !ok {
		t.Fatal("status not answered")
	}
	if got := jsonx.MarshalString(o.Val("hostName")); got != `"Ann"` {
		t.Fatalf("hostName %s", got)
	}
	if got := jsonx.MarshalString(o.Val("client")); got != `{"joined":true,"hostUrl":"`+host.URL+`","memberId":"mem_1","name":"Ben","email":"ben@example.invalid","avatar":null,"teamName":"Design","state":"connecting","lastError":null}` {
		t.Fatalf("client %s", got)
	}
	if got := jsonx.MarshalString(o.Val("membership")); got != `{"memberId":"mem_1","name":"Ben","email":"ben@example.invalid","avatar":null}` {
		t.Fatalf("membership %s", got)
	}
	if o.Val("hosting") != false || o.Val("member") != true || !o.Has("hostSettings") || !o.Has("relay") {
		t.Fatalf("status %s", jsonx.MarshalString(o))
	}
	for what, want := range map[string]string{
		"channels": `{"hosting":false,"member":true}`,
		"drafts":   `{"hosting":false,"member":true,"value":null}`,
	} {
		o, ok := s.teamMemberRead(ctx, what)
		if !ok || jsonx.MarshalString(o) != want {
			t.Fatalf("%s: %v %v", what, ok, o)
		}
	}
	if _, ok := s.teamMemberRead(ctx, "host-invites"); ok {
		t.Fatal("host-invites answered")
	}
	data, status, _, err := s.teamMemberRelay(ctx, "/api/team/channels")
	if err != nil || status != 200 || jsonx.MarshalString(data) != `{"channels":[]}` {
		t.Fatalf("relay %v %d %v", data, status, err)
	}

	// Hosting too: a woken Node hosts.
	if _, err := db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', '{"team":{"host":{"enabled":true}}}', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.teamMemberRead(ctx, "status"); ok {
		t.Fatal("answered while hosting")
	}
	if _, _, _, err := s.teamMemberRelay(ctx, "/api/team/channels"); err == nil {
		t.Fatal("relayed while hosting")
	}
	if _, err := db.Exec(`DELETE FROM app_settings`); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALMA_NODE_IDLE_TEAMREADS", "1")
	if _, ok := s.teamMemberRead(ctx, "channels"); ok {
		t.Fatal("kill switch")
	}
}
