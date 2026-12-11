package providers

import (
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// testSeal is safe-storage.ts encryptString with a made-up key: "enc:" +
// base64("\0an1" | nonce | AES-256-GCM).
func testSeal(t *testing.T, key []byte, v string) string {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, 12)
	out := append([]byte{0x00, 0x61, 0x6e, 0x31}, nonce...)
	return "enc:" + base64.StdEncoding.EncodeToString(gcm.Seal(out, nonce, []byte(v), nil))
}

// G338: providerForModel in Go — the route a model takes (an exact listing
// first, then a `*` pattern, case-insensitive), its key opened as Node's
// openKey opens it, the provider's own key otherwise.
func TestG338ModelAPIKey(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	old := KeyRoutesKey
	t.Cleanup(func() { KeyRoutesKey = old })
	KeyRoutesKey = func() string { return base64.StdEncoding.EncodeToString(key) }

	plain := "plain:" + base64.StdEncoding.EncodeToString([]byte("k-plain"))
	routes := `[
		{"id":"pat","apiKey":"` + testSeal(t, key, "k-claude") + `","models":[],"modelPatterns":["Claude-*"]},
		{"id":" exact ","apiKey":"` + plain + `","models":[" claude-x "]},
		{"id":"pat","apiKey":"plain:ZHVw","models":["dup-id"]},
		{"id":"raw","apiKey":"k-raw","models":["raw-model"]},
		{"id":"empty","apiKey":"","models":["empty-model"]},
		{"id":"badenc","apiKey":"` + testSeal(t, make([]byte, 32), "k-other") + `","models":["badenc-model"]},
		{"id":"electron","apiKey":"enc:` + base64.StdEncoding.EncodeToString([]byte("v10xxxxxxxxxxxxxxxxxxxxxxxxxxxx")) + `","models":["electron-model"]},
		null, 7, {"apiKey":"no-id","models":["noid"]}
	]`
	col := sql.NullString{String: routes, Valid: true}
	for _, c := range []struct {
		model, want string
		err         error
	}{
		{"claude-x", "k-plain", nil},         // exact listing wins over the earlier pattern
		{"claude-sonnet-5", "k-claude", nil}, // pattern, case-insensitive
		{"CLAUDE-", "k-claude", nil},         // `*` matches nothing too
		{"xclaude-y", "own", nil},            // the pattern is anchored
		{"dup-id", "own", nil},               // a repeated id is dropped
		{"raw-model", "k-raw", nil},          // an unsealed key is itself
		{"empty-model", "own", nil},          // no key: the provider's
		{"badenc-model", "own", nil},         // sealed with another key: the provider's
		{"electron-model", "", ErrKeyRouteNodeOnly},
		{"noid", "own", nil},
		{"", "own", nil},
		{"gpt-5", "own", nil},
	} {
		got, err := ModelAPIKey("own", col, c.model)
		if !errors.Is(err, c.err) || got != c.want {
			t.Errorf("%q: %q %v, want %q %v", c.model, got, err, c.want, c.err)
		}
	}

	// Without the keychain key a sealed key does not open.
	KeyRoutesKey = nil
	if got, err := ModelAPIKey("own", col, "claude-sonnet-5"); err != nil || got != "own" {
		t.Errorf("no key: %q %v", got, err)
	}
	// No routes, null, a JSON string holding them, and a column that is not JSON.
	for raw, want := range map[string]string{"": "own", "null": "own", "[]": "own", `"[{\"id\":\"s\",\"apiKey\":\"k-s\",\"models\":[\"m\"]}]"`: "k-s"} {
		if got, err := ModelAPIKey("own", sql.NullString{String: raw, Valid: true}, "m"); err != nil || got != want {
			t.Errorf("%s: %q %v", raw, got, err)
		}
	}
	if got, err := ModelAPIKey("own", sql.NullString{}, "m"); err != nil || got != "own" {
		t.Errorf("null column: %q %v", got, err)
	}
	if _, err := ModelAPIKey("own", sql.NullString{String: "[", Valid: true}, "m"); err == nil {
		t.Error("bad JSON read as no routes")
	}
}

func TestG338KeyRoutesOf(t *testing.T) {
	old := routetest.DB(t, `CREATE TABLE providers (id TEXT PRIMARY KEY, api_key TEXT);
INSERT INTO providers VALUES ('p', 'k');`)
	if v := KeyRoutesOf(old, "p"); v.Valid {
		t.Fatalf("no column: %+v", v)
	}
	db := routetest.DB(t, `CREATE TABLE providers (id TEXT PRIMARY KEY, api_key TEXT, key_routes TEXT);
INSERT INTO providers VALUES ('p', 'k', '[]');`)
	if v := KeyRoutesOf(db, "p"); v.String != "[]" || !v.Valid {
		t.Fatalf("column: %+v", v)
	}
	if v := KeyRoutesOf(db, "missing"); v.Valid {
		t.Fatalf("missing: %+v", v)
	}
	if v := KeyRoutesOf(nil, "p"); v.Valid {
		t.Fatal("nil db")
	}
}
