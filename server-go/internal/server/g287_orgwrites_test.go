package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/chanops"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/teamhost"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

type g287Sync struct {
	typ  string
	data any
}

// g287Host is a team Go hosts with Node idle (G283), a fake bridge whose
// thread-sync broadcasts are recorded.
func g287Host(t *testing.T) (*Server, *sql.DB, int, *[]g287Sync) {
	t.Helper()
	return g287HostWith(t, nil)
}

// g287HostWith is g287Host with the Runtime's config edited by edit.
func g287HostWith(t *testing.T, edit func(s *Server, c *teamhost.Config)) (*Server, *sql.DB, int, *[]g287Sync) {
	t.Helper()
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOST", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOSTPREP", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMSTATUS", "")
	t.Setenv(teamhost.OrgWritesEnv, "")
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
	settingsJSON := `{"team":{"host":{"enabled":true,"port":` + strconv.Itoa(port) + `,"name":"Org","email":"org@example.invalid","relay":false}}}`
	if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', ?, 'x', 'x')`, settingsJSON); err != nil {
		t.Fatal(err)
	}
	var synced []g287Sync
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db}
	s.Bridge = &nodebridge.Client{Idle: func() bool { return true }, IdleSync: func(typ string, data any) {
		synced = append(synced, g287Sync{typ, data})
	}}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	cfg := teamhost.Config{ListenHost: "127.0.0.1", DB: s.DB, DataDir: t.TempDir(), NodeIdle: s.nodeIdle}
	if edit != nil {
		edit(s, &cfg)
	}
	s.TeamHost = teamhost.New(cfg)
	t.Cleanup(s.TeamHost.Close)
	s.teamHostIdle(ctx)
	if !s.TeamHost.Idle() {
		t.Fatal("not hosting idle")
	}
	return s, db, port, &synced
}

func g287Op(t *testing.T, s *Server, body string) *jsonx.Object {
	t.Helper()
	o, ok := s.teamOrgWrite(context.Background(), g287Obj(t, body))
	if !ok {
		t.Fatalf("%s: left to Node", body)
	}
	return o
}

func g287Obj(t *testing.T, body string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(body))
	o, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		t.Fatalf("%s: %v", body, err)
	}
	return o
}

func g287Audit(t *testing.T, db *sql.DB) (string, string) {
	t.Helper()
	var action, detail string
	if err := db.QueryRow(`SELECT action, detail FROM team_audit ORDER BY id DESC LIMIT 1`).Scan(&action, &detail); err != nil {
		t.Fatal(err)
	}
	return action, detail
}

// TestG287OrgChannelWrites: channel, share, unshare and archive are
// TeamCore's writes, answered as writeTeamForGo answers, Node left idle.
func TestG287OrgChannelWrites(t *testing.T) {
	s, db, _, synced := g287Host(t)
	ctx := context.Background()
	chanRe := func(id, name, kind, archived string) *regexp.Regexp {
		return regexp.MustCompile(`^\{"value":\{"threadId":"` + regexp.QuoteMeta(id) + `","name":"` + name + `","kind":"` + kind +
			`","createdAt":"[0-9T:.Z-]{24}","archivedAt":` + archived + `\}\}$`)
	}

	// channel: trimmed, in the workspace, flagged, registered, audited.
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, created_at, updated_at) VALUES ('ws1', 'w', 'w', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	got := g287Op(t, s, `{"op":"channel","name":"  Design  ","workspaceId":"ws1"}`)
	v, _ := jsonx.AsObject(got.Val("value"))
	id, _ := v.Val("threadId").(string)
	if !chanRe(id, "Design", "channel", "null").MatchString(jsonx.MarshalString(got)) {
		t.Fatalf("channel %s", jsonx.MarshalString(got))
	}
	var title, meta, ws string
	if err := db.QueryRow(`SELECT title, metadata, workspace_id FROM chat_threads WHERE id = ?`, id).Scan(&title, &meta, &ws); err != nil ||
		title != "Design" || meta != `{"teamChannel":true}` || ws != "ws1" {
		t.Fatalf("thread %q %s %q %v", title, meta, ws, err)
	}
	if a, d := g287Audit(t, db); a != "channel.create" || d != `{"threadId":"`+id+`","name":"Design"}` {
		t.Fatalf("audit %s %s", a, d)
	}
	// A blank name is 'general'.
	if got := g287Op(t, s, `{"op":"channel","name":"   "}`); !regexp.MustCompile(`"name":"general"`).MatchString(jsonx.MarshalString(got)) {
		t.Fatalf("blank %s", jsonx.MarshalString(got))
	}

	// share: one of the organizer's threads.
	var own string
	if err := threadshttp.WriteTx(ctx, db, func(tx *sql.Tx) error {
		var err error
		own, err = chanops.CreateThreadTx(ctx, tx, "Plans", nil, nil, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	*synced = nil
	got = g287Op(t, s, `{"op":"share","threadId":"`+own+`"}`)
	if !chanRe(own, "Plans", "thread", "null").MatchString(jsonx.MarshalString(got)) {
		t.Fatalf("share %s", jsonx.MarshalString(got))
	}
	if len(*synced) != 1 || (*synced)[0].typ != "thread_updated" {
		t.Fatalf("synced %v", *synced)
	}
	row, _ := jsonx.AsObject((*synced)[0].data)
	rowMeta, _ := jsonx.AsObject(row.Val("metadata"))
	if row.Val("id") != own || rowMeta.Val("teamShared") != true {
		t.Fatalf("thread_updated %s", jsonx.MarshalString(row))
	}
	if a, d := g287Audit(t, db); a != "thread.share" || d != `{"threadId":"`+own+`","name":"Plans"}` {
		t.Fatalf("audit %s %s", a, d)
	}
	// Idempotent: the channel again, nothing written or broadcast.
	*synced = nil
	var audits int
	db.QueryRow(`SELECT COUNT(*) FROM team_audit`).Scan(&audits)
	if got := g287Op(t, s, `{"op":"share","threadId":"`+own+`"}`); !chanRe(own, "Plans", "thread", "null").MatchString(jsonx.MarshalString(got)) {
		t.Fatalf("share again %s", jsonx.MarshalString(got))
	}
	var audits2 int
	db.QueryRow(`SELECT COUNT(*) FROM team_audit`).Scan(&audits2)
	if audits2 != audits || len(*synced) != 0 {
		t.Fatalf("share again wrote: audits %d→%d synced %d", audits, audits2, len(*synced))
	}
	if got := g287Op(t, s, `{"op":"share","threadId":"nope"}`); jsonx.MarshalString(got) != `{"error":{"status":404,"message":"No such thread"}}` {
		t.Fatalf("missing %s", jsonx.MarshalString(got))
	}
	var cron string
	threadshttp.WriteTx(ctx, db, func(tx *sql.Tx) error {
		var err error
		cron, err = chanops.CreateThreadTx(ctx, tx, "Daily", nil, nil, nil)
		return err
	})
	db.Exec(`UPDATE chat_threads SET metadata = '{"isCron":true}' WHERE id = ?`, cron)
	if got := g287Op(t, s, `{"op":"share","threadId":"`+cron+`"}`); jsonx.MarshalString(got) != `{"error":{"status":400,"message":"Cron threads cannot be shared"}}` {
		t.Fatalf("cron %s", jsonx.MarshalString(got))
	}

	// unshare: a channel is not a shared thread; the shared one goes.
	if got := g287Op(t, s, `{"op":"unshare","id":"`+id+`"}`); jsonx.MarshalString(got) != `{"error":{"status":400,"message":"Not a shared thread"}}` {
		t.Fatalf("unshare channel %s", jsonx.MarshalString(got))
	}
	*synced = nil
	if got := g287Op(t, s, `{"op":"unshare","id":"`+own+`"}`); jsonx.MarshalString(got) != `{"value":true}` {
		t.Fatalf("unshare %s", jsonx.MarshalString(got))
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM team_channels WHERE thread_id = ?`, own).Scan(&n)
	db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = ?`, own).Scan(&meta)
	if n != 0 || meta != `{"teamShared":false}` || len(*synced) != 1 {
		t.Fatalf("unshared: rows %d meta %s synced %d", n, meta, len(*synced))
	}
	if a, d := g287Audit(t, db); a != "thread.unshare" || d != `{"threadId":"`+own+`"}` {
		t.Fatalf("audit %s %s", a, d)
	}
	if got := g287Op(t, s, `{"op":"unshare","id":"`+own+`"}`); jsonx.MarshalString(got) != `{"value":true}` {
		t.Fatalf("unshare again %s", jsonx.MarshalString(got))
	}

	// archive: invalid first, then assertChannel, then the write.
	if got := g287Op(t, s, `{"op":"archive","id":"`+id+`","invalid":{"status":400,"message":"archived required"}}`); jsonx.MarshalString(got) != `{"error":{"status":400,"message":"archived required"}}` {
		t.Fatalf("invalid %s", jsonx.MarshalString(got))
	}
	if got := g287Op(t, s, `{"op":"archive","id":"nope","archived":true}`); jsonx.MarshalString(got) != `{"error":{"status":404,"message":"Not a team channel"}}` {
		t.Fatalf("archive missing %s", jsonx.MarshalString(got))
	}
	if got := g287Op(t, s, `{"op":"archive","id":"`+id+`","archived":true}`); !chanRe(id, "Design", "channel", `"[0-9T:.Z-]{24}"`).MatchString(jsonx.MarshalString(got)) {
		t.Fatalf("archive %s", jsonx.MarshalString(got))
	}
	if a, d := g287Audit(t, db); a != "channel.archive" || d != `{"threadId":"`+id+`"}` {
		t.Fatalf("audit %s %s", a, d)
	}
	if got := g287Op(t, s, `{"op":"archive","id":"`+id+`","archived":false}`); !chanRe(id, "Design", "channel", "null").MatchString(jsonx.MarshalString(got)) {
		t.Fatalf("unarchive %s", jsonx.MarshalString(got))
	}
	if a, _ := g287Audit(t, db); a != "channel.unarchive" {
		t.Fatalf("audit %s", a)
	}
}

// TestG287OrgInvite: createInvite's row and audit, the code returned once
// with the host's port, relay and LAN addresses.
func TestG287OrgInvite(t *testing.T) {
	s, db, port, _ := g287Host(t)
	before := time.Now()
	got := g287Op(t, s, `{"op":"invite","name":"Bob"}`)
	v, _ := jsonx.AsObject(got.Val("value"))
	inv, _ := jsonx.AsObject(v.Val("invite"))
	if inv == nil || v.Val("port") != float64(port) {
		t.Fatalf("invite %s", jsonx.MarshalString(got))
	}
	if keys := strings.Join(v.Keys(), ","); keys != "invite,port,relay,lanAddresses" {
		t.Fatalf("keys %s", keys)
	}
	if _, ok := jsonx.AsObject(v.Val("relay")); !ok {
		t.Fatalf("relay %s", jsonx.MarshalString(v.Val("relay")))
	}
	code, _ := inv.Val("code").(string)
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{12}$`).MatchString(code) {
		t.Fatalf("code %q", code)
	}
	h := sha256.Sum256([]byte(code))
	if inv.Val("id") != hex.EncodeToString(h[:]) {
		t.Fatal("id is not sha256(code)")
	}
	exp, err := time.Parse(time.RFC3339Nano, inv.Val("expiresAt").(string))
	if err != nil || exp.Before(before.Add(7*24*time.Hour-time.Second)) || exp.After(time.Now().Add(7*24*time.Hour+time.Second)) {
		t.Fatalf("expiresAt %v %v", inv.Val("expiresAt"), err)
	}
	var name sql.NullString
	var expires string
	if err := db.QueryRow(`SELECT name, expires_at FROM team_invites WHERE code_hash = ?`, inv.Val("id")).Scan(&name, &expires); err != nil ||
		name.String != "Bob" || expires != inv.Val("expiresAt") {
		t.Fatalf("row %v %q %v", name, expires, err)
	}
	if a, d := g287Audit(t, db); a != "invite.create" || d != `{"name":"Bob","expiresAt":"`+expires+`"}` {
		t.Fatalf("audit %s %s", a, d)
	}
	got = g287Op(t, s, `{"op":"invite"}`)
	v, _ = jsonx.AsObject(got.Val("value"))
	inv, _ = jsonx.AsObject(v.Val("invite"))
	if err := db.QueryRow(`SELECT name FROM team_invites WHERE code_hash = ?`, inv.Val("id")).Scan(&name); err != nil || name.Valid {
		t.Fatalf("unnamed %v %v", name, err)
	}
	if _, d := g287Audit(t, db); !regexp.MustCompile(`^\{"name":null,"expiresAt":"`).MatchString(d) {
		t.Fatalf("audit %s", d)
	}
}

// TestG287OrgWritesGate: the kill switch, or Go not hosting, leaves the
// ops to Node.
func TestG287OrgWritesGate(t *testing.T) {
	s, _, _, _ := g287Host(t)
	b := g287Obj(t, `{"op":"channel","name":"x"}`)
	t.Setenv(teamhost.OrgWritesEnv, "1")
	if _, ok := s.teamOrgWrite(context.Background(), b); ok {
		t.Fatal("kill switch ignored")
	}
	t.Setenv(teamhost.OrgWritesEnv, "")
	for _, body := range []string{`{"op":"channel","name":5}`, `{"op":"policy"}`, `{"op":"share"}`, `{"op":"archive","id":"x","invalid":"bad"}`} {
		if _, ok := s.teamOrgWrite(context.Background(), g287Obj(t, body)); ok {
			t.Fatalf("%s answered in Go", body)
		}
	}
	s.TeamHost.Close()
	if _, ok := s.teamOrgWrite(context.Background(), b); ok {
		t.Fatal("answered with no idle listener")
	}
}
