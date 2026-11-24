package teamhost

import (
	"context"
	"database/sql"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

const teamSchema = `
CREATE TABLE team_members (id TEXT PRIMARY KEY, name TEXT NOT NULL, role TEXT NOT NULL, status TEXT NOT NULL, token_hash TEXT,
  invited_at TEXT NOT NULL, joined_at TEXT, revoked_at TEXT, last_seen_at TEXT, avatar TEXT);
CREATE TABLE team_invites (code_hash TEXT PRIMARY KEY, name TEXT, created_at TEXT NOT NULL, expires_at TEXT NOT NULL, used_by TEXT, used_at TEXT);
CREATE TABLE team_channels (thread_id TEXT PRIMARY KEY);
CREATE TABLE team_policy (id INTEGER PRIMARY KEY CHECK (id = 1), data TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE team_audit (id INTEGER PRIMARY KEY AUTOINCREMENT, ts TEXT NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL, detail TEXT);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT, message TEXT);
`

// newGoFake is newFake with the team tables in a real database: the
// listener reads and writes them itself.
func newGoFake(t *testing.T, settings string) (*fakeNode, *Runtime, *sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "chat_threads.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(teamSchema); err != nil {
		t.Fatal(err)
	}
	f, rt := newFake(t)
	rt.cfg.DB = func() *sql.DB { return db }
	rt.cfg.DataDir = dir
	rt.cfg.Settings = func(context.Context) (*jsonx.Object, error) {
		if settings == "" {
			return nil, nil
		}
		v, err := jsonx.Parse([]byte(settings))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o, nil
	}
	return f, rt, db, dir
}

func addMember(t *testing.T, db *sql.DB, id, name, token string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO team_members (id, name, role, status, token_hash, invited_at, joined_at) VALUES (?, ?, 'member', 'active', ?, ?, ?)`,
		id, name, sha256Hex(token), "2026-01-0"+id[len(id)-1:]+"T00:00:00.000Z", "2026-01-01T00:00:00.000Z"); err != nil {
		t.Fatal(err)
	}
}

func TestGoReads(t *testing.T) {
	f, rt, db, dir := newGoFake(t, `{"team":{"host":{"name":"  Crew  ","email":" Ann@Example.com "}}}`)
	addMember(t, db, "m1", "Ann", "alma_tm_good")
	addMember(t, db, "m2", "Bob", "alma_tm_other")

	for _, auth := range []string{"", "Bearer nope", "bearer alma_tm_good", "Bearer alma_tm_bad"} {
		res, body := get(t, rt, "GET", "/api/team/me", auth, nil)
		if res.StatusCode != 401 || body != `{"error":"Unauthorized"}` || res.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("me %q: %d %s", auth, res.StatusCode, body)
		}
	}
	res, body := get(t, rt, "GET", "/api/team/me", "Bearer   alma_tm_good  ", nil)
	if res.StatusCode != 200 || body != `{"member":{"id":"m1","name":"Ann","avatar":null,"role":"member","status":"active","invitedAt":"2026-01-01T00:00:00.000Z","joinedAt":"2026-01-01T00:00:00.000Z","revokedAt":null,"lastSeenAt":null},"teamName":"Crew"}` {
		t.Fatalf("me: %d %s", res.StatusCode, body)
	}
	var seen sql.NullString
	_ = db.QueryRow(`SELECT last_seen_at FROM team_members WHERE id = 'm1'`).Scan(&seen)
	if !seen.Valid {
		t.Fatal("me did not touch the member")
	}

	_, body = get(t, rt, "GET", "/api/team/members", "Bearer alma_tm_good", nil)
	want := `{"organizer":{"id":"organizer","name":"Crew","avatar":"` + sha256Hex("ann@example.com") + `"},"members":[{"id":"m1","name":"Ann","avatar":null,"status":"active","online":false},{"id":"m2","name":"Bob","avatar":null,"status":"active","online":false}],"teamName":"Crew"}`
	if body != want {
		t.Fatalf("members:\n%s\nwant\n%s", body, want)
	}

	_, body = get(t, rt, "GET", "/api/team/policy", "Bearer alma_tm_good", nil)
	if body != `{"policy":{"mode":"on_mention","topics":[],"rate":{"perMember":null,"perChannel":null},"updatedAt":null}}` {
		t.Fatalf("default policy: %s", body)
	}
	_, _ = db.Exec(`INSERT INTO team_policy (id, data, updated_at) VALUES (1, ?, 'T1')`,
		`{"mode":"topics","topics":[" Go ","go","",5,"中文"],"rate":{"perMember":2.7,"perChannel":0},"updatedAt":"x"}`)
	_, body = get(t, rt, "GET", "/api/team/policy", "Bearer alma_tm_good", nil)
	if body != `{"policy":{"mode":"topics","topics":["Go","中文"],"rate":{"perMember":2,"perChannel":null},"updatedAt":"T1"}}` {
		t.Fatalf("policy: %s", body)
	}

	// Files: only what a team channel message refers to.
	_ = os.MkdirAll(filepath.Join(dir, "gallery_cache"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "gallery_cache", "a b.png"), []byte("PNG"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "gallery_cache", "private.png"), []byte("PNG"), 0o644)
	_, _ = db.Exec(`INSERT INTO team_channels VALUES ('t1')`)
	_, _ = db.Exec(`INSERT INTO chat_messages VALUES ('x', 't1', '{"url":"http://localhost:1/api/gallery/cache/a b.png"}'), ('y', 't2', '/api/gallery/cache/private.png')`)
	res, body = get(t, rt, "GET", "/api/team/files/a%20b.png", "Bearer alma_tm_good", nil)
	if res.StatusCode != 200 || body != "PNG" || res.Header.Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("file: %d %s %v", res.StatusCode, body, res.Header)
	}
	for _, p := range []string{"private.png", ".hidden", "..%2Fx", "nope.png"} {
		res, body = get(t, rt, "GET", "/api/team/files/"+p, "Bearer alma_tm_good", nil)
		if res.StatusCode != 404 || body != `{"error":"Not found"}` {
			t.Fatalf("file %s: %d %s", p, res.StatusCode, body)
		}
	}
	// A bad escape is Express's 400: Node's view op says so.
	get(t, rt, "GET", "/api/team/files/%E0%A4", "Bearer alma_tm_good", nil)
	f.mu.Lock()
	if n := len(f.calls); n != 1 || f.calls[0] != "view:file" {
		t.Fatalf("bad escape: calls %v", f.calls)
	}
	f.calls = nil
	f.mu.Unlock()

	// The catch-all, and what may still match a route in Express.
	if res, body := get(t, rt, "GET", "/favicon.ico", "", nil); res.StatusCode != 404 || body != `{"error":"Not found"}` {
		t.Fatalf("catch-all: %d %s", res.StatusCode, body)
	}
	for _, p := range []string{"/API/team/me", "/invite/", "//", "/%61pi"} {
		if res, _ := get(t, rt, "GET", p, "", nil); res.StatusCode != 418 {
			t.Fatalf("%s went %d, want Node", p, res.StatusCode)
		}
	}
	// ping and the invite page take the name from settings.
	if _, body := get(t, rt, "GET", "/api/team/ping", "", nil); body != `{"ok":true,"team":"Crew","version":1}` {
		t.Fatalf("ping: %s", body)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, "view") {
			t.Fatalf("a read went through the bridge: %v", f.calls)
		}
	}
}

func TestGoReadsKillSwitch(t *testing.T) {
	t.Setenv(ReadsEnv, "1")
	f, rt, db, _ := newGoFake(t, `{}`)
	addMember(t, db, "m1", "Ann", "alma_tm_good")
	get(t, rt, "GET", "/api/team/policy", "Bearer good", nil)
	if res, _ := get(t, rt, "GET", "/favicon.ico", "", nil); res.StatusCode != 418 {
		t.Fatalf("catch-all answered in Go with %s=1", ReadsEnv)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 || f.calls[0] != "view:policy" {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestNormalizePolicyDefers(t *testing.T) {
	for _, data := range []string{`{"topics":["Σ"]}`, `{"rate":{"perMember":"5"}}`, `{"rate":{"perMember":{}}}`} {
		v, _ := jsonx.Parse([]byte(data))
		o, _ := jsonx.AsObject(v)
		if _, err := normalizePolicy(o, nil); err == nil {
			t.Fatalf("%s did not defer", data)
		}
	}
	v, _ := jsonx.Parse([]byte(`{"mode":"silent","topics":"x","rate":[],"x":1}`))
	o, _ := jsonx.AsObject(v)
	p, err := normalizePolicy(o, "u")
	if err != nil || jsonx.MarshalString(p) != `{"mode":"silent","topics":[],"rate":{"perMember":null,"perChannel":null},"updatedAt":"u"}` {
		t.Fatalf("%v %s", err, jsonx.MarshalString(p))
	}
	if r, ok := normalizeRate(true); !ok || r != float64(1) {
		t.Fatal("true is 1")
	}
	if r, _ := normalizeRate(1e9); r != float64(10000) {
		t.Fatal("rate cap")
	}
}

// TestTeamName: the team's own name wins, cut to 64 UTF-16 units; blank or
// absent is the organizer's name.
func TestTeamName(t *testing.T) {
	for _, c := range []struct{ settings, want string }{
		{`{"team":{"host":{"name":"Org","email":"o@x","teamName":"  Crew  "}}}`, "Crew"},
		{`{"team":{"host":{"name":"Org","email":"o@x","teamName":"   "}}}`, "Org"},
		{`{"team":{"host":{"name":"Org","email":"o@x","teamName":7}}}`, "Org"},
		{`{"team":{"host":{"name":"Org","email":"o@x"}}}`, "Org"},
		{`{"team":{"host":{"name":"Org","email":"o@x","teamName":"` + strings.Repeat("a", 70) + `"}}}`, strings.Repeat("a", 64)},
	} {
		_, rt, _, _ := newGoFake(t, c.settings)
		got, err := rt.teamName(context.Background())
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.settings, got, err, c.want)
		}
	}
}

func TestHostIdentityFallbacks(t *testing.T) {
	key := "x." + strings.TrimRight(b64url(`{"email":"Relay@Example.com"}`), "=") + ".y"
	_, rt, _, _ := newGoFake(t, `{"team":{"host":{"name":"  ","email":" "}},"mobileRelay":{"registrationKey":"`+key+`"}}`)
	name, avatar, err := rt.hostIdentity(context.Background())
	if err != nil || name == "" || avatar != sha256Hex("relay@example.com") {
		t.Fatalf("%q %v %v", name, avatar, err)
	}
	_, rt, _, _ = newGoFake(t, `{"team":{"host":{"name":"N","email":"Ä@x"}}}`)
	if _, _, err := rt.hostIdentity(context.Background()); err == nil {
		t.Fatal("a non-ASCII email did not defer")
	}
	_, rt, _, _ = newGoFake(t, `{"team":"x"}`)
	if _, avatar, err := rt.hostIdentity(context.Background()); err != nil || avatar != nil {
		t.Fatalf("%v %v", avatar, err)
	}
}

func TestBearerAndNoRoute(t *testing.T) {
	if tok, _, ok := bearerToken([]string{"Bearer  x"}); ok || tok != "" {
		t.Fatal("a latin1 header is Node's")
	}
	if tok, present, ok := bearerToken([]string{"Bearer \t alma_tm_a \n"}); !ok || !present || tok != "alma_tm_a" {
		t.Fatalf("%q", tok)
	}
	for p, want := range map[string]bool{"/x": true, "/": false, "/Invite": false, "/ws": false, "/a%2f": false, "/a\\b": false, "": false, "/x/": true} {
		if noRoute(p) != want {
			t.Fatalf("noRoute(%q) != %v", p, want)
		}
	}
}

func b64url(s string) string { return base64.URLEncoding.EncodeToString([]byte(s)) }
