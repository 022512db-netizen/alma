//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"
)

func ctSecretName() string {
	return "CT_" + strings.ToUpper(strings.ReplaceAll(uniq("S"), "-", "_"))
}

func ctSecret(c *ctClient, name string) map[string]any {
	return findBy(c.get("/api/secrets").Want(200).Obj()["secrets"].([]any), "name", name)
}

var secretShape = obj{"name": "string", "note": "string|null", "env": "bool", "createdAt": "string", "updatedAt": "string", "encrypted": "bool"}

func TestCtSecretsCRUD(t *testing.T) {
	c := newClient(t)
	name := ctSecretName()
	t.Cleanup(func() { c.del("/api/secrets/" + esc(name)) })

	// route: GET /api/secrets
	list := c.get("/api/secrets").Want(200).Obj()
	assertShape(t, "secrets", list, obj{"secrets": arr{secretShape}})

	// route: POST /api/secrets
	s := c.post("/api/secrets", map[string]any{"name": name, "value": "s3cret", "note": "ct note"}).Want(200).Obj()
	assertShape(t, "created", s, obj{"secret": secretShape})
	sec := s["secret"].(map[string]any)
	// env defaults to true for a new secret; the value is never returned.
	if sec["name"] != name || sec["note"] != "ct note" || sec["env"] != true || sec["value"] != nil {
		t.Fatalf("created: %v", sec)
	}
	listed := ctSecret(c, name)
	if listed == nil || listed["note"] != "ct note" || listed["value"] != nil || strings.Contains(string(c.get("/api/secrets").Body), "s3cret") {
		t.Fatalf("listed: %v", listed)
	}

	// Metadata-only update (no value): note cleared with null, env toggled.
	s = c.post("/api/secrets", map[string]any{"name": name, "note": nil, "env": false}).Want(200).Obj()
	if dig(s, "secret", "note") != nil || dig(s, "secret", "env") != false {
		t.Fatalf("meta update: %v", s)
	}
	// An empty value is a metadata update too; omitted fields are kept.
	s = c.post("/api/secrets", map[string]any{"name": name, "value": "", "note": "n2"}).Want(200).Obj()
	if dig(s, "secret", "note") != "n2" || dig(s, "secret", "env") != false {
		t.Fatalf("empty-value update: %v", s)
	}
	// A new value keeps note and env when they are not given.
	s = c.post("/api/secrets", map[string]any{"name": name, "value": "v2"}).Want(200).Obj()
	if dig(s, "secret", "note") != "n2" || dig(s, "secret", "env") != false {
		t.Fatalf("value update: %v", s)
	}

	// Validation.
	for _, bad := range []any{nil, map[string]any{}, map[string]any{"name": ""}, map[string]any{"name": 5, "value": "x"}} {
		if r := c.post("/api/secrets", bad).Want(400).Obj(); r["error"] != "name is required" {
			t.Fatalf("POST %v: %v", bad, r)
		}
	}
	if r := c.post("/api/secrets", map[string]any{"name": name, "value": 5}).Want(400).Obj(); r["error"] != "value must be a string" {
		t.Fatalf("POST non-string value: %v", r)
	}
	for _, n := range []string{"lower_case", "1ABC", "HAS-DASH"} {
		if r := c.post("/api/secrets", map[string]any{"name": n, "value": "x"}).Want(400).Obj(); !strings.Contains(str(r["error"]), "env-var style") {
			t.Fatalf("POST name %q: %v", n, r)
		}
	}
	if r := c.post("/api/secrets", map[string]any{"name": "ALMA_CT", "value": "x"}).Want(400).Obj(); r["error"] != "The ALMA_ prefix is reserved for Alma itself." {
		t.Fatalf("POST reserved: %v", r)
	}
	missing := ctSecretName()
	if r := c.post("/api/secrets", map[string]any{"name": missing, "note": "x"}).Want(400).Obj(); r["error"] != "No secret named "+missing {
		t.Fatalf("meta update of a missing secret: %v", r)
	}

	// route: DELETE /api/secrets/:name
	if r := c.del("/api/secrets/" + esc(name)).Want(200).Obj(); r["removed"] != true {
		t.Fatalf("DELETE: %v", r)
	}
	if ctSecret(c, name) != nil {
		t.Fatalf("secret still listed")
	}
	if r := c.del("/api/secrets/" + esc(name)).Want(404).Obj(); r["error"] != "No secret named "+name {
		t.Fatalf("DELETE again: %v", r)
	}
	if ctServer() == "go" && b24HasLog(t) {
		for _, needle := range []string{"[secrets-b52] updated a secret's metadata in Go", "[secrets-b52] removed a secret in Go"} {
			eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
		}
	}
}
