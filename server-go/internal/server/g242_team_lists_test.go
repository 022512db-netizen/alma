package server

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

// TestG242TeamLists: host-invites and host-members answered while Node is
// idle, as readTeamForGo builds them.
func TestG242TeamLists(t *testing.T) {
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
	ctx := context.Background()
	if err := teamhost.EnsureTables(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO team_members (id, name, avatar, role, status, token_hash, invited_at, joined_at, revoked_at, last_seen_at) VALUES
			('m2', 'Cy', NULL, 'member', 'revoked', 'h2', '2026-12-02T00:00:00.000Z', NULL, '2026-12-03T00:00:00.000Z', NULL),
			('m1', 'Bo', 'abc', 'member', 'active', 'h1', '2026-12-01T00:00:00.000Z', '2026-12-01T01:00:00.000Z', NULL, '2026-12-04T00:00:00.000Z')`,
		`INSERT INTO team_invites (code_hash, name, created_at, expires_at, used_by, used_at) VALUES
			('c1', NULL, '2026-12-01T00:00:00.000Z', '2026-12-08T00:00:00.000Z', 'm1', '2026-12-01T01:00:00.000Z'),
			('c2', 'Dee', '2026-12-05T00:00:00.000Z', '2026-12-12T00:00:00.000Z', NULL, NULL)`,
		`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', '{}', 'x', 'x')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}

	o, ok := s.teamHostListIdle(ctx, "host-invites")
	if want := `{"hosting":false,"member":false,"value":[{"id":"c2","name":"Dee","createdAt":"2026-12-05T00:00:00.000Z","expiresAt":"2026-12-12T00:00:00.000Z","usedBy":null,"usedAt":null},{"id":"c1","name":null,"createdAt":"2026-12-01T00:00:00.000Z","expiresAt":"2026-12-08T00:00:00.000Z","usedBy":"m1","usedAt":"2026-12-01T01:00:00.000Z"}]}`; !ok || jsonx.MarshalString(o) != want {
		t.Fatalf("invites %v %s", ok, jsonx.MarshalString(o))
	}
	if _, err := db.Exec(`INSERT INTO team_membership (id, host_url, token, member_id, name, email, avatar, team_name, joined_at)
		VALUES (1, 'https://example.invalid', 'tok', 'mem_1', 'Ben', 'ben@example.invalid', NULL, 'Design', '2026-12-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	o, ok = s.teamHostListIdle(ctx, "host-members")
	if want := `{"hosting":false,"member":true,"value":[{"id":"m1","name":"Bo","avatar":"abc","role":"member","status":"active","invitedAt":"2026-12-01T00:00:00.000Z","joinedAt":"2026-12-01T01:00:00.000Z","revokedAt":null,"lastSeenAt":"2026-12-04T00:00:00.000Z"},{"id":"m2","name":"Cy","avatar":null,"role":"member","status":"revoked","invitedAt":"2026-12-02T00:00:00.000Z","joinedAt":null,"revokedAt":"2026-12-03T00:00:00.000Z","lastSeenAt":null}],"connected":[]}`; !ok || jsonx.MarshalString(o) != want {
		t.Fatalf("members %v %s", ok, jsonx.MarshalString(o))
	}
	// Through teamRead, as the routes ask.
	if o, err := s.teamRead(ctx, "host-members", nil); err != nil || o.Val("member") != true {
		t.Fatalf("teamRead %v %v", o, err)
	}

	// Not answered: another read, the kill switch, a hosting server, Node up,
	// a BLOB Node would hand on as a Buffer.
	if _, ok := s.teamHostListIdle(ctx, "channels"); ok {
		t.Fatal("channels answered")
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMLISTS", "1")
	if _, ok := s.teamHostListIdle(ctx, "host-members"); ok {
		t.Fatal("kill switch")
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMLISTS", "")
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = '{"team":{"host":{"enabled":true}}}'`); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.teamHostListIdle(ctx, "host-invites"); ok {
		t.Fatal("hosting answered")
	}
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = '{}'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO team_invites (code_hash, name, created_at, expires_at) VALUES ('c3', x'00', '2026-12-06T00:00:00.000Z', 'z')`); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.teamHostListIdle(ctx, "host-invites"); ok {
		t.Fatal("a BLOB answered")
	}
	s.Child.Demand("test")
	if _, ok := s.teamHostListIdle(ctx, "host-members"); ok {
		t.Fatal("Node up answered")
	}
}
