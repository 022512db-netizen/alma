package providers

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/secrets"
)

func g402Key(t *testing.T, key []byte) {
	old := KeyRoutesKey
	t.Cleanup(func() { KeyRoutesKey = old })
	KeyRoutesKey = func() string {
		if key == nil {
			return ""
		}
		return base64.StdEncoding.EncodeToString(key)
	}
}

func g402Stored(t *testing.T, r *rig, id string) []any {
	t.Helper()
	var s *string
	if err := r.db.QueryRow(`select key_routes from providers where id = ?`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	if s == nil {
		return nil
	}
	v, err := jsonx.Parse([]byte(*s))
	if err != nil {
		t.Fatal(err)
	}
	return v.([]any)
}

// G402: a provider with per-model keys is saved in Go, each key sealed as
// provider-key-routes.ts sealKeyRoutes seals it, and never shown back.
func TestG402SavesSealedKeyRoutes(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	g402Key(t, key)
	r := newRig(t)
	w, err := r.do(t, "POST", "/api/providers", `{"id":"p1","name":"GW","type":"openai","apiKey":"sk-main","keyRoutes":[{"id":" r1 ","name":" Claude ","apiKey":" sk-claude ","models":[" claude-x ","claude-x",""],"modelPatterns":["claude-*"]},{"id":"r2","apiKey":"","models":["m"]},{"id":"r1","apiKey":"sk-dup"},"bad",{"apiKey":"sk-noid"}]}`)
	if err != nil || w.Code != 201 {
		t.Fatalf("create: %v %d %s", err, w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "sk-claude") || !strings.Contains(w.Body.String(), `"keyRoutes":[{"id":"r1","apiKey":"","models":["claude-x"],"name":"Claude","modelPatterns":["claude-*"],"hasKey":true}]`) {
		t.Fatalf("create answer %s", w.Body.String())
	}
	routes := g402Stored(t, r, "p1")
	if len(routes) != 1 {
		t.Fatalf("stored %v", routes)
	}
	sealed, _ := routes[0].(*jsonx.Object).Val("apiKey").(string)
	if !strings.HasPrefix(sealed, "enc:") {
		t.Fatalf("not sealed: %.8s", sealed)
	}
	if v, err := secrets.OpenKey(key, sealed); err != nil || v != "sk-claude" {
		t.Fatalf("opens to %q %v", v, err)
	}
	if k, err := ModelAPIKey("sk-main", KeyRoutesOf(r.db, "p1"), "claude-y"); err != nil || k != "sk-claude" {
		t.Fatalf("route key %q %v", k, err)
	}

	// A route sent back blank keeps its key; a new blank one is dropped; a
	// new key is sealed.
	w, err = r.do(t, "PUT", "/api/providers/p1", `{"keyRoutes":[{"id":"r1","apiKey":"","models":["claude-x"]},{"id":"r3","apiKey":"","models":["z"]},{"id":"r4","apiKey":"sk-four","models":["four"]}]}`)
	if err != nil || w.Code != 200 || strings.Contains(w.Body.String(), "sk-four") {
		t.Fatalf("update: %v %d %s", err, w.Code, w.Body.String())
	}
	routes = g402Stored(t, r, "p1")
	if len(routes) != 2 {
		t.Fatalf("stored after update %v", jsonx.MarshalString(routes))
	}
	if routes[0].(*jsonx.Object).Val("apiKey") != sealed {
		t.Fatal("the blank route did not keep its sealed key")
	}
	if got := jsonx.MarshalString(routes[0]); got != `{"id":"r1","apiKey":"`+sealed+`","models":["claude-x"]}` {
		t.Fatalf("route shape %s", got)
	}
	k4, _ := routes[1].(*jsonx.Object).Val("apiKey").(string)
	if v, _ := secrets.OpenKey(key, k4); v != "sk-four" {
		t.Fatal("new key not sealed")
	}

	// null, or nothing with a key: the column is NULL.
	for _, body := range []string{`{"keyRoutes":null}`, `{"keyRoutes":[{"id":"r9","apiKey":""}]}`, `{"keyRoutes":"not json"}`} {
		r.do(t, "PUT", "/api/providers/p1", `{"keyRoutes":[{"id":"r1","apiKey":"sk-x"}]}`)
		if w, err := r.do(t, "PUT", "/api/providers/p1", body); err != nil || w.Code != 200 {
			t.Fatalf("%s: %v %d", body, err, w.Code)
		}
		if g402Stored(t, r, "p1") != nil {
			t.Fatalf("%s: column not NULL", body)
		}
	}
	// A posted JSON string is parsed as Node parses it.
	r.do(t, "PUT", "/api/providers/p1", `{"keyRoutes":"[{\"id\":\"s\",\"apiKey\":\"sk-s\"}]"}`)
	if got := g402Stored(t, r, "p1"); len(got) != 1 || got[0].(*jsonx.Object).Val("id") != "s" {
		t.Fatalf("string routes %v", got)
	}
	// A missing provider is still a 404.
	if w, err := r.do(t, "PUT", "/api/providers/none", `{"keyRoutes":[]}`); err != nil || w.Code != 404 {
		t.Fatalf("missing: %v %d", err, w.Code)
	}
}

// Without the keychain key the key is kept "plain:", as Node keeps it; with
// no key source at all the write is Node's.
func TestG402PlainWithoutKey(t *testing.T) {
	g402Key(t, nil)
	r := newRig(t)
	if w, err := r.do(t, "POST", "/api/providers", `{"id":"p2","name":"GW","type":"openai","keyRoutes":[{"id":"r","apiKey":"sk-p"}]}`); err != nil || w.Code != 201 {
		t.Fatalf("create: %v %d", err, w.Code)
	}
	routes := g402Stored(t, r, "p2")
	if got := routes[0].(*jsonx.Object).Val("apiKey"); got != "plain:"+base64.StdEncoding.EncodeToString([]byte("sk-p")) {
		t.Fatalf("plain form %v", got)
	}
	KeyRoutesKey = nil
	if _, err := r.do(t, "PUT", "/api/providers/p2", `{"keyRoutes":[{"id":"r","apiKey":"sk-q"}]}`); err != errDefer {
		t.Fatalf("no key source: %v", err)
	}
}
