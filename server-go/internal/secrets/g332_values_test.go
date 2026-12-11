package secrets

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// g332Key is a made-up key: the bytes 1..32.
const g332Key = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA="

// g332Node is what safe-storage.ts's encryptString wrote with g332Key for
// "tok-example-π-123456" (node --experimental-strip-types, a made-up value).
const g332Node = "enc:AGFuMeSeZQhviu4YTC2EySG0E0cpnpa+/h/o9+Mm3RkreTLHVFCncNKDZFJ7wh9LMN9cFcs="

const g332Schema = `CREATE TABLE secrets (name TEXT PRIMARY KEY, encrypted_value TEXT NOT NULL, note TEXT, env INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);`

func TestG332Key(t *testing.T) {
	if k := Key(g332Key); len(k) != 32 || k[0] != 1 || k[31] != 32 {
		t.Fatalf("key %v", k)
	}
	url := strings.NewReplacer("+", "-", "/", "_").Replace(g332Key)
	if k := Key(" " + url[:20] + "\n" + url[20:]); len(k) != 32 || k[31] != 32 {
		t.Fatalf("url-safe with junk: %v", k)
	}
	for _, v := range []string{"", "short", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		if Key(v) != nil {
			t.Errorf("%q is not a key", v)
		}
	}
	if got := string(nodeBase64("aGk=ignored")); got != "hi" {
		t.Errorf("stops at '=': %q", got)
	}
	if got := string(nodeBase64("aGkx" + "Y")); got != "hi1" {
		t.Errorf("a lone trailing character: %q", got)
	}
}

func TestG332OpenNodeSeal(t *testing.T) {
	key := Key(g332Key)
	v, err := openValue(key, g332Node)
	if err != nil || v != "tok-example-"+string(rune(0x3c0))+"-123456" {
		t.Fatalf("Node's seal: %q %v", v, err)
	}
	wrong := make([]byte, 32)
	for _, c := range []struct {
		key    []byte
		stored string
		want   string
		node   bool
	}{
		{nil, g332Node, "", false},   // no key: Node's decrypt is null
		{wrong, g332Node, "", false}, // a failed open is null too
		{key, "plain:" + base64.StdEncoding.EncodeToString([]byte("plain-value")), "plain-value", false},
		{nil, "plain:aGk=", "hi", false},
		{key, "enc:" + base64.StdEncoding.EncodeToString([]byte("v10xxxx")), "", true}, // Electron Alma's
		{key, "enc:" + base64.StdEncoding.EncodeToString([]byte("raw-bytes")), "raw-bytes", false},
		{key, "enc:" + base64.StdEncoding.EncodeToString([]byte{0xff, 0xfe}), "", true},
		{key, "plain:" + base64.StdEncoding.EncodeToString([]byte{0xff}), "", true},
		{key, "other", "", false},
	} {
		got, err := openValue(c.key, c.stored)
		if got != c.want || errors.Is(err, errNodeOnly) != c.node {
			t.Errorf("%q: %q %v", c.stored, got, err)
		}
	}
}

func TestG332Seal(t *testing.T) {
	key := Key(g332Key)
	sealed, err := sealValue(key, "abc")
	if err != nil || !strings.HasPrefix(sealed, "enc:") {
		t.Fatalf("%q %v", sealed, err)
	}
	raw, _ := base64.StdEncoding.DecodeString(sealed[4:])
	if string(raw[:4]) != "\x00an1" || len(raw) != 4+12+3+16 {
		t.Fatalf("layout %x", raw)
	}
	if v, err := openValue(key, sealed); v != "abc" || err != nil {
		t.Fatalf("back %q %v", v, err)
	}
	if again, _ := sealValue(key, "abc"); again == sealed {
		t.Fatal("the nonce is not random")
	}
	if plain, _ := sealValue(nil, "abc"); plain != "plain:YWJj" {
		t.Fatalf("no key: %q", plain)
	}
}

func TestG332Values(t *testing.T) {
	key := Key(g332Key)
	sealed, _ := sealValue(key, "sealed-value-1")
	db := routetest.DB(t, g332Schema)
	if _, err := db.Exec(`INSERT INTO secrets VALUES ('A', ?, NULL, 1, 'c', 'u'), ('B', 'plain:cGxhaW4tdmFsdWU=', NULL, 0, 'c', 'u'), ('C', ?, NULL, 1, 'c', 'u'), ('D', 'plain:', NULL, 1, 'c', 'u')`,
		sealed, g332Node); err != nil {
		t.Fatal(err)
	}
	vals, why := Values(db, key)
	if why != "" || len(vals) != 3 || vals[0] != (Value{"A", "sealed-value-1", true}) || vals[1] != (Value{"B", "plain-value", false}) || vals[2].Name != "C" {
		t.Fatalf("%+v %q", vals, why)
	}
	// Without the key the sealed ones are left out, as Node's null is.
	if vals, why := Values(db, nil); why != "" || len(vals) != 1 || vals[0].Name != "B" {
		t.Fatalf("no key: %+v %q", vals, why)
	}
	if _, err := db.Exec(`INSERT INTO secrets VALUES ('E', ?, NULL, 1, 'c', 'u')`, "enc:"+base64.StdEncoding.EncodeToString([]byte("v11xxxx"))); err != nil {
		t.Fatal(err)
	}
	if vals, why := Values(db, key); vals != nil || why == "" {
		t.Fatalf("Electron's seal: %+v %q", vals, why)
	}
	if _, why := Values(routetest.DB(t, ``), key); why == "" {
		t.Fatal("no table")
	}
}

func TestG332SealPlain(t *testing.T) {
	ctx := context.Background()
	key := Key(g332Key)
	db := routetest.DB(t, g332Schema)
	if _, err := db.Exec(`INSERT INTO secrets VALUES ('P', 'plain:cGxhaW4tdmFsdWU=', 'n', 0, 'c', 'u'), ('E', 'plain:', NULL, 1, 'c', 'u'), ('S', ?, NULL, 1, 'c', 'u')`, g332Node); err != nil {
		t.Fatal(err)
	}
	if n, err := SealPlain(ctx, db, nil); n != 0 || err != nil {
		t.Fatalf("no key: %d %v", n, err)
	}
	n, err := SealPlain(ctx, db, key)
	if n != 1 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	var enc, note, updated string
	var env int
	if err := db.QueryRow(`SELECT encrypted_value, note, env, updated_at FROM secrets WHERE name = 'P'`).Scan(&enc, &note, &env, &updated); err != nil {
		t.Fatal(err)
	}
	if v, _ := openValue(key, enc); !strings.HasPrefix(enc, "enc:") || v != "plain-value" || note != "n" || env != 0 || len(updated) != 24 {
		t.Fatalf("sealed row %q %q %d %q", enc, note, env, updated)
	}
	if err := db.QueryRow(`SELECT encrypted_value FROM secrets WHERE name = 'E'`).Scan(&enc); err != nil || enc != "plain:" {
		t.Fatalf("an empty one is left: %q", enc)
	}
	if n, err := SealPlain(ctx, db, key); n != 0 || err != nil {
		t.Fatalf("again: %d %v", n, err)
	}
}

func setupG332(t *testing.T, key string) (*sql.DB, *router.Registry, *int) {
	t.Helper()
	db := routetest.DB(t, g332Schema+`INSERT INTO secrets VALUES ('GH', 'enc:xyz', 'n', 0, 'c', 'u')`)
	drops := 0
	reg := router.New("")
	RegisterKeyedWrites(reg, func() *sql.DB { return db }, func(context.Context) error { drops++; return nil }, func() string { return key })
	return db, reg, &drops
}

func TestG332PostValue(t *testing.T) {
	db, reg, drops := setupG332(t, g332Key)
	key := Key(g332Key)
	for body, want := range map[string]string{
		`{"name":"lower","value":"x"}`:                           "Secret names must be env-var style: A-Z, digits and _ , starting with a letter (e.g. GH_TOKEN).",
		`{"name":"A\n","value":"x"}`:                             "Secret names must be env-var style: A-Z, digits and _ , starting with a letter (e.g. GH_TOKEN).",
		`{"name":"ALMA_KEY","value":"x"}`:                        "The ALMA_ prefix is reserved for Alma itself.",
		`{"name":"` + strings.Repeat("A", 65) + `","value":"x"}`: "Secret names must be env-var style: A-Z, digits and _ , starting with a letter (e.g. GH_TOKEN).",
	} {
		got := routetest.Want(t, reg, "POST", "/api/secrets", body, 400).(*jsonx.Object)
		if got.Val("error") != want {
			t.Errorf("%s: %v", body, got.Val("error"))
		}
	}
	if *drops != 0 {
		t.Fatalf("drops %d", *drops)
	}

	// A new secret: sealed, env on, note null unless given.
	if got := meta(t, routetest.Want(t, reg, "POST", "/api/secrets", `{"name":"NEW_TOKEN","value":"new-value-1"}`, 200)); !strings.HasPrefix(got, `{"name":"NEW_TOKEN","note":null,"env":true,"createdAt":"`) || !strings.HasSuffix(got, `","encrypted":true}`) {
		t.Fatalf("new: %s", got)
	}
	var enc, created, updated string
	if err := db.QueryRow(`SELECT encrypted_value, created_at, updated_at FROM secrets WHERE name = 'NEW_TOKEN'`).Scan(&enc, &created, &updated); err != nil {
		t.Fatal(err)
	}
	if v, _ := openValue(key, enc); v != "new-value-1" || created != updated || len(created) != 24 {
		t.Fatalf("stored %q %q %q", v, created, updated)
	}
	// An existing one keeps its note and env unless given; created_at stays.
	if got := meta(t, routetest.Want(t, reg, "POST", "/api/secrets", `{"name":"GH","value":"gh-value","note":5,"env":"yes"}`, 200)); got != `{"name":"GH","note":"n","env":false,"createdAt":"c","encrypted":true}` {
		t.Fatalf("existing: %s", got)
	}
	if got := meta(t, routetest.Want(t, reg, "POST", "/api/secrets", `{"name":"GH","value":"gh-value-2","note":null,"env":true}`, 200)); got != `{"name":"GH","note":null,"env":true,"createdAt":"c","encrypted":true}` {
		t.Fatalf("note null: %s", got)
	}
	if err := db.QueryRow(`SELECT encrypted_value FROM secrets WHERE name = 'GH'`).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if v, _ := openValue(key, enc); v != "gh-value-2" {
		t.Fatalf("GH %q", v)
	}
	if *drops != 3 {
		t.Fatalf("drops %d", *drops)
	}

	// Without the keychain key the value is stored plain, as Node does.
	db2, reg2, _ := setupG332(t, "")
	if got := meta(t, routetest.Want(t, reg2, "POST", "/api/secrets", `{"name":"P","value":"abc","note":"x"}`, 200)); !strings.HasSuffix(got, `"encrypted":false}`) {
		t.Fatalf("plain: %s", got)
	}
	if err := db2.QueryRow(`SELECT encrypted_value FROM secrets WHERE name = 'P'`).Scan(&enc); err != nil || enc != "plain:YWJj" {
		t.Fatalf("plain stored %q %v", enc, err)
	}

	// The kill switch, and a registry with no key func, leave it to Node.
	t.Setenv("ALMA_NODE_SECRET_VALUES", "1")
	if _, err := routetest.Do(t, reg, "POST", "/api/secrets", `{"name":"K","value":"v"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("kill switch: %v", err)
	}
	t.Setenv("ALMA_NODE_SECRET_VALUES", "")
	_, plainReg, _ := setupB52(t)
	if _, err := routetest.Do(t, plainReg, "POST", "/api/secrets", `{"name":"K","value":"v"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no key func: %v", err)
	}
}
