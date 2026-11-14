//go:build contract

package contract

import "testing"

func ctCopilotAccount(c *ctClient, id string) map[string]any {
	return findBy(c.get("/api/copilot/accounts").Want(200).Obj()["accounts"].([]any), "id", id)
}

// The native app runs GitHub's device flow itself and posts the token with
// the username; that path never calls GitHub. (Without a username Alma
// asks GitHub for the user — not exercised: real network.)
func TestCtCopilotAccounts(t *testing.T) {
	c := newClient(t)
	login := uniq("ct-gh")
	t.Cleanup(func() { c.del("/api/copilot/accounts/" + esc(login)) })

	// route: GET /api/copilot/accounts
	list := c.get("/api/copilot/accounts").Want(200).Obj()
	assertShape(t, "accounts", list, obj{"authenticated": "bool", "accounts": arr{obj{"id": "string", "username": "string", "avatar?": "string"}}})
	if findBy(list["accounts"].([]any), "id", login) != nil {
		t.Fatalf("account exists before the test")
	}

	// route: POST /api/copilot/accounts
	for _, bad := range []any{nil, map[string]any{}, map[string]any{"accessToken": ""}, map[string]any{"accessToken": 5, "username": login}} {
		if r := c.post("/api/copilot/accounts", bad).Want(400).Obj(); r["error"] != "accessToken is required" {
			t.Fatalf("POST %v: %v", bad, r)
		}
	}
	for _, u := range []string{"-bad", "has space", "a/b"} {
		if r := c.post("/api/copilot/accounts", map[string]any{"accessToken": "gho_ct", "username": u}).Want(400).Obj(); r["error"] != "invalid username" {
			t.Fatalf("POST username %q: %v", u, r)
		}
	}
	info := c.post("/api/copilot/accounts", map[string]any{"accessToken": "gho_ct", "username": login, "avatar": "https://example.invalid/a.png"}).Want(200).Obj()
	assertShape(t, "saved account", info, obj{"id": login, "username": login, "avatar": "https://example.invalid/a.png"})

	list = c.get("/api/copilot/accounts").Want(200).Obj()
	if list["authenticated"] != true {
		t.Fatalf("authenticated after save: %v", list)
	}
	if a := findBy(list["accounts"].([]any), "id", login); a == nil || a["username"] != login {
		t.Fatalf("listed account: %v", a)
	}
	// Saving again overwrites; a non-string avatar is stored as "".
	info = c.post("/api/copilot/accounts", map[string]any{"accessToken": "gho_ct2", "username": login, "avatar": 3}).Want(200).Obj()
	if info["avatar"] != "" {
		t.Fatalf("avatar: %v", info)
	}
	if a := ctCopilotAccount(c, login); a == nil || a["avatar"] != "" {
		t.Fatalf("overwritten account: %v", a)
	}

	// route: DELETE /api/copilot/accounts/:id
	if r := c.del("/api/copilot/accounts/" + esc(login)).Want(200).Obj(); r["success"] != true {
		t.Fatalf("DELETE: %v", r)
	}
	if ctCopilotAccount(c, login) != nil {
		t.Fatalf("account still listed after DELETE")
	}
	// Removing an unknown (valid) id succeeds; an invalid id is rejected.
	c.del("/api/copilot/accounts/" + esc(login)).Want(200)
	if r := c.del("/api/copilot/accounts/" + esc("-bad")).Want(400).Obj(); r["error"] != "invalid account id" {
		t.Fatalf("DELETE invalid id: %v", r)
	}
}
