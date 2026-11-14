//go:build contract

package contract

import (
	"testing"
	"time"
)

// Offline contract: tokens are stored and reported, never used. Profile
// and quota are only asked while signed out (the sandbox has no Claude CLI
// credentials either), where they answer {} without a network call.
func TestCtClaudeSubLifecycle(t *testing.T) {
	c := newClient(t)
	t.Cleanup(func() { c.del("/api/claude-subscription/tokens") })

	// route: DELETE /api/claude-subscription/tokens
	if r := c.del("/api/claude-subscription/tokens").Want(200).Obj(); r["success"] != true {
		t.Fatalf("logout: %v", r)
	}
	// route: GET /api/claude-subscription/status
	st := c.get("/api/claude-subscription/status").Want(200).Obj()
	assertShape(t, "status signed out", st, obj{"authenticated": false, "tokenValid": false})

	// route: GET /api/claude-subscription/profile
	if p := c.get("/api/claude-subscription/profile").Want(200).Obj(); len(p) != 0 {
		t.Fatalf("profile signed out: %v", p)
	}
	// route: GET /api/claude-subscription/quota
	if q := c.get("/api/claude-subscription/quota").Want(200).Obj(); len(q) != 0 {
		t.Fatalf("quota signed out: %v", q)
	}

	// route: POST /api/claude-subscription/tokens
	for _, bad := range []any{nil, map[string]any{}, map[string]any{"access_token": "a"}, map[string]any{"access_token": "", "refresh_token": "r"}, map[string]any{"access_token": "a", "refresh_token": 1}} {
		if r := c.post("/api/claude-subscription/tokens", bad).Want(400).Obj(); r["error"] != "access_token and refresh_token are required" {
			t.Fatalf("POST %v: %v", bad, r)
		}
	}
	// A token valid for an hour: authenticated and valid (no refresh needed).
	if r := c.post("/api/claude-subscription/tokens", map[string]any{
		"access_token": "ct-access", "refresh_token": "ct-refresh", "expires_in": 3600, "scope": "user:inference",
	}).Want(200).Obj(); r["success"] != true {
		t.Fatalf("save tokens: %v", r)
	}
	st = c.get("/api/claude-subscription/status").Want(200).Obj()
	assertShape(t, "status signed in", st, obj{"authenticated": true, "tokenValid": true})

	// expires_at wins over expires_in.
	c.post("/api/claude-subscription/tokens", map[string]any{
		"access_token": "ct-access2", "refresh_token": "ct-refresh2", "expires_at": float64(time.Now().Add(2 * time.Hour).UnixMilli()),
	}).Want(200)
	assertShape(t, "status expires_at", c.get("/api/claude-subscription/status").Want(200).Obj(), obj{"authenticated": true, "tokenValid": true})

	c.del("/api/claude-subscription/tokens").Want(200)
	assertShape(t, "status after logout", c.get("/api/claude-subscription/status").Want(200).Obj(), obj{"authenticated": false, "tokenValid": false})
}
