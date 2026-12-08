package mcpoauth

import (
	"path/filepath"
	"testing"
	"time"

	appstore "github.com/yetone/alma/server-go/internal/store"
)

func TestG58PrepareState(t *testing.T) {
	db, err := appstore.Open(filepath.Join(t.TempDir(), appstore.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE mcp_oauth_tokens (id TEXT PRIMARY KEY, server_id TEXT NOT NULL, access_token TEXT, refresh_token TEXT, expires_at INTEGER, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	add := func(id string, at, rt, exp any) {
		if _, err := db.Exec(`INSERT INTO mcp_oauth_tokens (id, server_id, access_token, refresh_token, expires_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'x', 'x')`, "r-"+id, id, at, rt, exp); err != nil {
			t.Fatal(err)
		}
	}
	tok := encrypt("tok-1")
	add("empty", "", nil, nil)
	add("null", nil, encrypt("r"), 1)
	add("forever", tok, nil, nil)
	add("zero", tok, nil, 0)
	add("later", tok, nil, now.Unix()+301)
	add("soon-refresh", tok, encrypt("r"), now.Unix()+300)
	add("soon-none", tok, "", now.Unix()+10)
	add("gone-none", tok, nil, now.Unix()-100)
	add("text-exp", tok, nil, "tomorrow")
	add("blob-token", []byte(tok), nil, nil)
	for _, c := range []struct {
		id, want string
		ok       bool
		token    string
		tokOK    bool
	}{
		{"missing", "no_token", true, "", true},
		{"empty", "no_token", true, "", true},
		{"null", "no_token", true, "", true},
		{"forever", "valid", true, "tok-1", true},
		{"zero", "valid", true, "tok-1", true},
		{"later", "valid", true, "tok-1", true},
		{"soon-refresh", "", false, "tok-1", true}, // refreshed by the SDK's auth: Node's
		{"soon-none", "needs_reauth", true, "tok-1", true},
		{"gone-none", "needs_reauth", true, "tok-1", true},
		{"text-exp", "", false, "", false},
		{"blob-token", "", false, "", false},
	} {
		got, ok := PrepareState(db, c.id, now)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: PrepareState = %q %v, want %q %v", c.id, got, ok, c.want, c.ok)
		}
		tk, ok := AccessToken(db, c.id)
		if tk != c.token || ok != c.tokOK {
			t.Errorf("%s: AccessToken = %q %v, want %q %v", c.id, tk, ok, c.token, c.tokOK)
		}
	}
	if has, ok := HasRow(db, "forever"); !has || !ok {
		t.Error("HasRow forever")
	}
	if has, ok := HasRow(db, "pending:https://x.test/"); has || !ok {
		t.Error("HasRow none")
	}
	db.Exec(`DROP TABLE mcp_oauth_tokens`)
	if _, ok := HasRow(db, "forever"); ok {
		t.Error("HasRow: no table")
	}
	if _, ok := PrepareState(db, "forever", now); ok {
		t.Error("no table: Node's")
	}
	if _, ok := AccessToken(db, "forever"); ok {
		t.Error("no table: Node's")
	}
}
