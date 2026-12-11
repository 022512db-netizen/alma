package server

import (
	"context"
	"database/sql"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

// TestG286TeamHostPrep: with no channel and the relay on but no code, an
// idle Node stays idle: Go creates 'general' (thread, flag, row, audit)
// and stores a relay code the way persistTeamHostSettings does, once.
func TestG286TeamHostPrep(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOST", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOSTPREP", "")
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
	port := g283FreePort(t)
	settingsJSON := `{"theme":"dark","team":{"other":1,"host":{"enabled":true,"port":` + strconv.Itoa(port) + `,"name":"Org","email":"org@example.invalid","extra":"kept"}}}`
	if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', ?, 'x', 'x')`, settingsJSON); err != nil {
		t.Fatal(err)
	}
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	s.TeamHost = teamhost.New(teamhost.Config{ListenHost: "127.0.0.1", DB: s.DB, DataDir: t.TempDir(), NodeIdle: s.nodeIdle})
	t.Cleanup(s.TeamHost.Close)
	stored := func() *jsonx.Object {
		o, err := s.Settings.Stored(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}

	if r := nodeServiceReason(stored(), false, false, false, false, false, false, s.teamHostGo(ctx, stored()), false); r != "" {
		t.Fatalf("reason %q", r)
	}
	s.teamHostIdle(ctx)
	if !s.TeamHost.Idle() || s.TeamHost.Addr() != "127.0.0.1:"+strconv.Itoa(port) {
		t.Fatalf("listener %q idle=%v", s.TeamHost.Addr(), s.TeamHost.Idle())
	}

	var id, name, kind string
	if err := db.QueryRow(`SELECT thread_id, name, kind FROM team_channels`).Scan(&id, &name, &kind); err != nil || name != "general" || kind != "channel" {
		t.Fatalf("channel %q %q %q %v", id, name, kind, err)
	}
	var title, meta, created, updated string
	if err := db.QueryRow(`SELECT title, metadata, created_at, updated_at FROM chat_threads WHERE id = ?`, id).Scan(&title, &meta, &created, &updated); err != nil {
		t.Fatal(err)
	}
	if title != "general" || meta != `{"teamChannel":true}` || created != updated {
		t.Fatalf("thread %q %s %q %q", title, meta, created, updated)
	}
	var action, detail string
	if err := db.QueryRow(`SELECT action, detail FROM team_audit WHERE actor = 'organizer'`).Scan(&action, &detail); err != nil ||
		action != "channel.create" || detail != `{"threadId":"`+id+`","name":"general"}` {
		t.Fatalf("audit %q %s %v", action, detail, err)
	}

	host, _ := jsonx.AsObject(stored().Val("team"))
	if host != nil {
		host, _ = jsonx.AsObject(host.Val("host"))
	}
	if host == nil {
		t.Fatal("no host settings")
	}
	code, _ := host.Val("relayCode").(string)
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`).MatchString(code) {
		t.Fatalf("relay code %q", code)
	}
	// {...readTeamHostSettings() minus avatar, ...stored host, ...patch}
	want := `{"enabled":true,"port":` + strconv.Itoa(port) + `,"name":"Org","teamName":"","email":"org@example.invalid","relay":true,"relayCode":"` + code + `","extra":"kept"}`
	if got := jsonx.MarshalString(host); got != want {
		t.Fatalf("host\n got %s\nwant %s", got, want)
	}
	team, _ := jsonx.AsObject(stored().Val("team"))
	if stored().Val("theme") != "dark" || team.Val("other") != float64(1) {
		t.Fatalf("settings %s", jsonx.MarshalString(stored()))
	}

	// Again: nothing more is written.
	s.teamHostIdle(ctx)
	var n, audits int
	if db.QueryRow(`SELECT COUNT(*) FROM team_channels`).Scan(&n) != nil || n != 1 ||
		db.QueryRow(`SELECT COUNT(*) FROM team_audit`).Scan(&audits) != nil || audits != 1 {
		t.Fatalf("channels %d audits %d", n, audits)
	}
	again, _ := jsonx.AsObject(stored().Val("team"))
	again, _ = jsonx.AsObject(again.Val("host"))
	if again.Val("relayCode") != code {
		t.Fatal("relay code minted again")
	}
}

// TestG286PersistHost: settings Go does not spread as JS does are left to
// Node.
func TestG286PersistHost(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	patch := jsonx.NewObject()
	patch.Set("relayCode", "c")
	for _, tc := range []struct {
		in string
		ok bool
	}{
		{`{"team":{"host":{"name":"n","email":"n@example.invalid"}}}`, true},
		{`{"team":{"host":{"name":"n","email":"n@example.invalid","relayCode":"bad"}}}`, true},
		{`{"team":"x","x":{"name":"n"}}`, false},
		{`{"team":{"host":"x"}}`, false},
	} {
		v, err := jsonx.Parse([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		st, _ := jsonx.AsObject(v)
		if got := teamhost.PersistHost(st, patch); got != tc.ok {
			t.Fatalf("%s: %v", tc.in, got)
		}
		if tc.ok {
			team, _ := jsonx.AsObject(st.Val("team"))
			host, _ := jsonx.AsObject(team.Val("host"))
			if host.Val("relayCode") != "c" || host.Val("name") != "n" || host.Val("avatar") != nil {
				t.Fatalf("%s: %s", tc.in, jsonx.MarshalString(st))
			}
		}
	}
}
