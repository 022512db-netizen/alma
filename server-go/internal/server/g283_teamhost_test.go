package server

import (
	"context"
	"database/sql"
	"net"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

func g283FreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

// TestG283TeamHostIdle: a hosting desktop keeps Node idle once the team
// has a channel and needs no relay code minted; Go binds the listener and
// answers the status read; hosting off stops it.
func TestG283TeamHostIdle(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOST", "")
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
	setSettings := func(v string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', ?, 'x', 'x')
			ON CONFLICT(id) DO UPDATE SET settings_data = excluded.settings_data`, v); err != nil {
			t.Fatal(err)
		}
	}
	hosting := `{"team":{"host":{"enabled":true,"port":` + strconv.Itoa(port) + `,"relay":false,"name":"Org"}}}`
	setSettings(hosting)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	s.TeamHost = teamhost.New(teamhost.Config{ListenHost: "127.0.0.1", DB: s.DB, DataDir: t.TempDir(), NodeIdle: s.nodeIdle})
	t.Cleanup(s.TeamHost.Close)
	st := func() *jsonx.Object {
		o, err := s.Settings.Stored(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}

	if !s.teamHostGo(ctx, st()) {
		t.Fatal("no channel yet: Go creates general (G286)")
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOSTPREP", "1")
	if s.teamHostGo(ctx, st()) {
		t.Fatal("no channel yet, G286 off: Node creates general")
	}
	if got := nodeServiceReason(st(), false, false, false, false, false, false, s.teamHostGo(ctx, st()), false); got != "team host" {
		t.Fatalf("reason %q", got)
	}
	if _, err := db.Exec(`INSERT INTO team_channels (thread_id, name, kind, created_at) VALUES ('c1', 'general', 'channel', '2026-12-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	if !s.teamHostGo(ctx, st()) {
		t.Fatal("hosting in Go")
	}
	setSettings(`{"team":{"host":{"enabled":true,"port":` + strconv.Itoa(port) + `,"relay":true}}}`)
	if s.teamHostGo(ctx, st()) {
		t.Fatal("relay on with no code, G286 off: Node mints it")
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOSTPREP", "")
	setSettings(hosting)
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOST", "1")
	if s.teamHostGo(ctx, st()) {
		t.Fatal("kill switch")
	}
	s.teamHostIdle(ctx)
	if s.TeamHost.Addr() != "" {
		t.Fatal("kill switch: listener started")
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOST", "")

	s.teamHostIdle(ctx)
	if !s.TeamHost.Idle() || s.TeamHost.Addr() != "127.0.0.1:"+strconv.Itoa(port) {
		t.Fatalf("listener %q idle=%v", s.TeamHost.Addr(), s.TeamHost.Idle())
	}
	s.teamHostIdle(ctx) // idempotent
	o, err := s.teamRead(ctx, "status", nil)
	if err != nil {
		t.Fatal(err)
	}
	hs, _ := jsonx.AsObject(o.Val("hostStatus"))
	relay, _ := jsonx.AsObject(o.Val("relay"))
	if o.Val("hosting") != true || hs == nil || hs.Val("running") != true || hs.Val("port") != float64(port) ||
		jsonx.MarshalString(hs.Val("connectedMembers")) != `[]` || hs.Val("channels") != float64(1) ||
		relay == nil || relay.Val("state") != "stopped" || relay.Val("url") != nil || o.Val("hostName") != "Org" {
		t.Fatalf("status %s", jsonx.MarshalString(o))
	}

	setSettings(`{"team":{"host":{"enabled":false}}}`)
	s.teamHostIdle(ctx)
	if s.TeamHost.Addr() != "" {
		t.Fatal("hosting off: listener still up")
	}
	if _, ok := s.teamHostStatusIdle(ctx, "status"); ok {
		t.Fatal("status answered with no listener")
	}
}

// TestG283TeamRelayIdleConfig: syncTeamRelay's config, nil without a code
// or a relay account.
func TestG283TeamRelayIdleConfig(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	parse := func(v string) *jsonx.Object {
		x, err := jsonx.Parse([]byte(v))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(x)
		return o
	}
	st := parse(`{"deviceName":"Desk","mobileRelay":{"serverUrl":"https://relay.example.invalid","registrationKey":"k-test"},"team":{"host":{"enabled":true,"relay":true,"relayCode":"code1code1code1code1","name":"Org","email":"org@example.invalid"}}}`)
	cfg, ok := teamhost.HostSettings(st)
	if !ok {
		t.Fatal("settings")
	}
	o := s.teamRelayIdleConfig(st, cfg)
	if o == nil || o.Val("serverUrl") != "https://relay.example.invalid" || o.Val("connectCode") != "code1code1code1code1" ||
		o.Val("registrationKey") != "k-test" || o.Val("deviceName") != "team:Desk" || o.Val("port") != float64(teamhost.DefaultPort) {
		t.Fatalf("config %s", jsonx.MarshalString(o))
	}
	st = parse(`{"team":{"host":{"enabled":true,"relay":true,"relayCode":"code1code1code1code1","name":"Org","email":"org@example.invalid"}}}`)
	cfg, _ = teamhost.HostSettings(st)
	if o := s.teamRelayIdleConfig(st, cfg); o != nil {
		t.Fatal("no relay account")
	}
}
