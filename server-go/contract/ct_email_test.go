//go:build contract

package contract

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// Email accounts here are always disabled and point at a closed loopback
// port, so no IMAP/SMTP connection ever leaves the machine. Inbox items
// are only created by a live IMAP poll, so the inbox routes are covered
// on their misses.

func ctEmailAccount(t *testing.T, c *ctClient, extra map[string]any) map[string]any {
	t.Helper()
	port := ctClosedPort(t)
	body := map[string]any{
		"email": uniq("ct") + "@example.invalid", "imapHost": "127.0.0.1", "imapPort": port, "imapSecure": false,
		"smtpHost": "127.0.0.1", "smtpPort": port, "smtpSecure": false,
		"username": "ct-user", "password": "ct-secret-pass", "enabled": false,
	}
	for k, v := range extra {
		body[k] = v
	}
	a := c.post("/api/email/accounts", body).Want(200).Obj()
	id := str(a["id"])
	if id == "" {
		t.Fatalf("POST /api/email/accounts: no id in %v", a)
	}
	t.Cleanup(func() { c.del("/api/email/accounts/" + esc(id)) })
	return a
}

var emailAccountShape = obj{
	"id": "string", "name": "string", "email": "string", "imapHost": "string", "imapPort": "number", "imapSecure": "bool",
	"smtpHost": "string", "smtpPort": "number", "smtpSecure": "bool", "username": "string", "enabled": "bool",
}

func TestEmailAccountsCRUD(t *testing.T) {
	c := newClient(t)
	// route: POST /api/email/accounts
	full := map[string]any{"email": "a@example.invalid", "imapHost": "127.0.0.1", "smtpHost": "127.0.0.1", "username": "u", "password": "p", "enabled": false}
	for _, field := range []string{"email", "imapHost", "smtpHost", "username", "password"} {
		body := map[string]any{}
		for k, v := range full {
			body[k] = v
		}
		body[field] = "  "
		errContains(t, c.post("/api/email/accounts", body).Want(400), field+" is required")
	}
	errContains(t, c.post("/api/email/accounts", map[string]any{}).Want(400), "email is required")

	a := ctEmailAccount(t, c, nil)
	assertShape(t, "created account", a, emailAccountShape)
	if _, ok := a["password"]; ok {
		t.Fatalf("account response carries the password")
	}
	if a["name"] != a["email"] || a["enabled"] != false || a["imapSecure"] != false {
		t.Fatalf("created account fields: %v", a)
	}
	id := str(a["id"])

	// Defaults: ports 993/465, secure on.
	d := ctEmailAccount(t, c, map[string]any{"imapPort": nil, "smtpPort": nil, "imapSecure": nil, "smtpSecure": nil, "name": "  CT named  "})
	assertShape(t, "defaults", d, obj{"imapPort": 993.0, "smtpPort": 465.0, "imapSecure": true, "smtpSecure": true, "name": "CT named"})

	// route: GET /api/email/accounts
	list := c.get("/api/email/accounts").Want(200).Arr()
	var mine map[string]any
	for _, x := range list {
		if m, _ := x.(map[string]any); str(m["id"]) == id {
			mine = m
		}
		if _, ok := x.(map[string]any)["password"]; ok {
			t.Fatalf("account list carries a password")
		}
	}
	if mine == nil {
		t.Fatalf("GET /api/email/accounts lacks %s", id)
	}
	assertShape(t, "listed account", mine, obj{"pendingCount": 0.0})

	// route: PUT /api/email/accounts/:id
	up := c.put("/api/email/accounts/"+esc(id), map[string]any{"name": "CT renamed", "password": "", "id": "hijack"}).Want(200).Obj()
	assertShape(t, "updated account", up, obj{"id": id, "name": "CT renamed", "enabled": false})
	if _, ok := up["password"]; ok {
		t.Fatalf("PUT response carries the password")
	}
	errContains(t, c.put("/api/email/accounts/"+uniq("ct-none"), map[string]any{"name": "x"}).Want(404), "Account not found")

	// route: DELETE /api/email/accounts/:id
	assertShape(t, "delete", c.del("/api/email/accounts/"+esc(id)).Want(200).Obj(), obj{"success": true})
	errContains(t, c.del("/api/email/accounts/"+esc(id)).Want(404), "Account not found")
	for _, x := range c.get("/api/email/accounts").Want(200).Arr() {
		if str(dig(x, "id")) == id {
			t.Fatalf("deleted account still listed")
		}
	}
}

func TestEmailAccountTestAndCheck(t *testing.T) {
	c := newClient(t)
	port := ctClosedPort(t)
	// route: POST /api/email/accounts/test
	r := c.post("/api/email/accounts/test", map[string]any{
		"imapHost": "127.0.0.1", "imapPort": port, "imapSecure": false,
		"smtpHost": "127.0.0.1", "smtpPort": port, "smtpSecure": false, "username": "u", "password": "p",
	}).Want(200).Obj()
	assertShape(t, "test closed port", r, obj{"imap": false, "smtp": false, "error": "string"})
	if e := str(r["error"]); !strings.Contains(e, "IMAP:") || !strings.Contains(e, "SMTP:") {
		t.Fatalf("test error %q names neither IMAP nor SMTP", e)
	}
	// An existing account can be tested without retyping the password.
	a := ctEmailAccount(t, c, nil)
	r = c.post("/api/email/accounts/test", map[string]any{
		"accountId": a["id"], "imapHost": "127.0.0.1", "imapPort": port, "imapSecure": false,
		"smtpHost": "127.0.0.1", "smtpPort": port, "smtpSecure": false,
	}).Want(200).Obj()
	assertShape(t, "test by accountId", r, obj{"imap": false, "smtp": false, "error": "string"})

	// route: POST /api/email/accounts/:id/check
	assertShape(t, "check unknown", c.post("/api/email/accounts/"+uniq("ct-none")+"/check", map[string]any{}).Want(200).Obj(), obj{"ingested": 0.0})
	bad := c.post("/api/email/accounts/"+esc(str(a["id"]))+"/check", map[string]any{}).Want(500).Obj()
	assertShape(t, "check unreachable", bad, obj{"error": "string"})
}

func TestEmailInboxMisses(t *testing.T) {
	c := newClient(t)
	// route: GET /api/email/inbox
	assertShape(t, "inbox", c.get("/api/email/inbox").Want(200).JSON(), arr{obj{"id": "string", "accountId": "string", "status": "string", "hasDraft": "bool"}})
	c.get("/api/email/inbox?status=pending&limit=5&accountId=" + uniq("ct")).Want(200)
	missing := uniq("ct-item")

	// route: GET /api/email/inbox/:id
	errContains(t, c.get("/api/email/inbox/"+missing).Want(404), "Inbox item not found")

	// route: PUT /api/email/inbox/:id/status
	errContains(t, c.put("/api/email/inbox/"+missing+"/status", map[string]any{"status": "archived"}).Want(400), "status must be pending|dismissed|done")
	errContains(t, c.put("/api/email/inbox/"+missing+"/status", map[string]any{"status": "done"}).Want(404), "Inbox item not found")

	// route: PUT /api/email/inbox/:id/draft
	errContains(t, c.put("/api/email/inbox/"+missing+"/draft", map[string]any{"to": "a@example.invalid", "subject": "s", "body": "b"}).Want(404), "Inbox item not found")

	// route: POST /api/email/inbox/:id/send
	errContains(t, c.post("/api/email/inbox/"+missing+"/send", map[string]any{}).Want(404), "Inbox item not found")
}

// TestEmailAccountRunnersSync: every account write starts or stops Node's
// IMAP runners (emailChannelManager.syncRunners). An enabled account on a
// closed port gets a runner whose failed connect sets status "error"; a
// disabled one never leaves "unknown". In Go mode the Go server writes the
// row and syncs Node's runners through the bridge.
func TestEmailAccountRunnersSync(t *testing.T) {
	c := newClient(t)
	statusOf := func(id string) string {
		for _, x := range c.get("/api/email/accounts").Want(200).Arr() {
			if str(dig(x, "id")) == id {
				return str(dig(x, "status"))
			}
		}
		return "<missing>"
	}
	// route: POST /api/email/accounts
	resp := c.post("/api/email/accounts", map[string]any{
		"email": uniq("ct") + "@example.invalid", "imapHost": "127.0.0.1", "imapPort": ctClosedPort(t), "imapSecure": false,
		"smtpHost": "127.0.0.1", "smtpPort": "2525", "username": "ct-user", "password": "ct-secret-pass", "notify": false,
	}).Want(200)
	// The response is the row in column order, without the password.
	keys := regexp.MustCompile(`"([a-zA-Z]+)":`).FindAllStringSubmatch(string(resp.Body), -1)
	var order []string
	for _, k := range keys {
		order = append(order, k[1])
	}
	if got := strings.Join(order, ","); got != "id,name,email,imapHost,imapPort,imapSecure,smtpHost,smtpPort,smtpSecure,username,enabled,notify,lastUid,uidValidity,lastCheckedAt,status,statusError,createdAt,updatedAt" {
		t.Fatalf("account keys %s", got)
	}
	on := resp.Obj()
	assertShape(t, "enabled account", on, obj{"enabled": true, "notify": true, "smtpPort": 2525.0, "smtpSecure": true, "status": "unknown", "lastUid": 0.0, "uidValidity": nil})
	onID := str(on["id"])
	t.Cleanup(func() { c.del("/api/email/accounts/" + esc(onID)) })
	eventually(t, 15*time.Second, "the new enabled account's runner reports its failed connect", func() bool { return statusOf(onID) == "error" })

	off := ctEmailAccount(t, c, nil)
	offID := str(off["id"])
	time.Sleep(500 * time.Millisecond)
	if st := statusOf(offID); st != "unknown" {
		t.Fatalf("disabled account status %q", st)
	}
	// route: PUT /api/email/accounts/:id
	up := c.put("/api/email/accounts/"+esc(offID), map[string]any{"enabled": true, "status": "unknown"}).Want(200).Obj()
	assertShape(t, "enable", up, obj{"enabled": true, "status": "unknown"})
	eventually(t, 15*time.Second, "the account enabled by PUT gets a runner", func() bool { return statusOf(offID) == "error" })

	// route: DELETE /api/email/accounts/:id
	assertShape(t, "delete", c.del("/api/email/accounts/"+esc(onID)).Want(200).Obj(), obj{"success": true})
	assertShape(t, "delete", c.del("/api/email/accounts/"+esc(offID)).Want(200).Obj(), obj{"success": true})
	errContains(t, c.del("/api/email/accounts/"+esc(onID)).Want(404), "Account not found")
}
