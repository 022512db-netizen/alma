//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Inbox items are only inserted by a live IMAP poll, so these tests seed
// them straight into the server's database (ctDB), as the poller would,
// and then judge every inbox route over HTTP on the exact response bytes.

func ctInboxItem(t *testing.T, db ctDBExec, id, account, status, created string, cols map[string]any) {
	t.Helper()
	db.exec(`INSERT INTO inbox_items (id, account_id, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, id, account, status, created, created)
	for k, v := range cols {
		db.exec(`UPDATE inbox_items SET "`+k+`" = ? WHERE id = ?`, v, id)
	}
	t.Cleanup(func() { db.exec(`DELETE FROM inbox_items WHERE id = ?`, id) })
}

type ctDBExec struct{ exec func(q string, args ...any) }

func wantBody(t *testing.T, r *ctResp, want string) {
	t.Helper()
	if got := string(r.Body); got != want {
		t.Fatalf("%s:\n got %s\nwant %s", r.what, got, want)
	}
}

func TestEmailInboxSeeded(t *testing.T) {
	c := newClient(t)
	sdb := ctDB(t)
	db := ctDBExec{exec: func(q string, args ...any) { ctExec(t, sdb, q, args...) }}
	acct := uniq("ct-acct")
	other := uniq("ct-acct")
	ctInboxItem(t, db, acct+"-1", acct, "pending", "2099-01-01T00:00:01.000Z", map[string]any{
		"uid": 11, "message_id": "<m1@x>", "subject": "S1", "from_addr": "f@x", "to_addrs": `["a@x","b@x"]`,
		"date": "Mon, 1 Jan 2099", "snippet": "hello", "body_text": "hello there", "attachments": `[{"filename":"x.pdf","size":3},{}]`,
		"draft": `{"to":["t@x"],"subject":"re","body":"b","extra":1}`,
	})
	ctInboxItem(t, db, acct+"-2", acct, "done", "2099-01-01T00:00:02.000Z", map[string]any{
		"attachments": `{}`, "draft": `{"to":"t@x","subject":"s","body":"b"}`, "sent_at": "2099-01-02T00:00:00.000Z",
	})
	ctInboxItem(t, db, acct+"-3", acct, "dismissed", "2099-01-01T00:00:03.000Z", map[string]any{"attachments": `not json`, "draft": `[1]`, "cc_addrs": `[]`})
	ctInboxItem(t, db, other+"-1", other, "pending", "2099-01-01T00:00:04.000Z", nil)

	i1 := `{"id":"` + acct + `-1","accountId":"` + acct + `","subject":"S1","from":"f@x","date":"Mon, 1 Jan 2099","snippet":"hello","status":"pending","hasDraft":true,"sentAt":null,"attachmentCount":2}`
	i2 := `{"id":"` + acct + `-2","accountId":"` + acct + `","subject":null,"from":null,"date":null,"snippet":null,"status":"done","hasDraft":false,"sentAt":"2099-01-02T00:00:00.000Z","attachmentCount":0}`
	i3 := `{"id":"` + acct + `-3","accountId":"` + acct + `","subject":null,"from":null,"date":null,"snippet":null,"status":"dismissed","hasDraft":false,"sentAt":null,"attachmentCount":0}`

	// route: GET /api/email/inbox
	wantBody(t, c.get("/api/email/inbox?accountId="+acct).Want(200), "["+i3+","+i2+","+i1+"]")
	wantBody(t, c.get("/api/email/inbox?accountId="+acct+"&status=pending").Want(200), "["+i1+"]")
	wantBody(t, c.get("/api/email/inbox?accountId="+acct+"&status=archived").Want(200), "["+i3+","+i2+","+i1+"]")
	wantBody(t, c.get("/api/email/inbox?accountId="+acct+"&limit=2").Want(200), "["+i3+","+i2+"]")
	wantBody(t, c.get("/api/email/inbox?accountId="+acct+"&limit=%201%20").Want(200), "["+i3+"]")
	wantBody(t, c.get("/api/email/inbox?accountId="+acct+"&limit=abc").Want(200), "["+i3+","+i2+","+i1+"]")
	wantBody(t, c.get("/api/email/inbox?accountId="+acct+"&limit=-1").Want(200), "["+i3+","+i2+","+i1+"]")
	all := c.get("/api/email/inbox?limit=1").Want(200).Arr()
	if len(all) != 1 || str(dig(all[0], "accountId")) != other {
		t.Fatalf("newest item across accounts: %v", all)
	}

	// route: GET /api/email/inbox/:id
	wantBody(t, c.get("/api/email/inbox/"+acct+"-1").Want(200),
		`{"id":"`+acct+`-1","accountId":"`+acct+`","uid":11,"messageId":"<m1@x>","subject":"S1","fromAddr":"f@x","toAddrs":["a@x","b@x"],"ccAddrs":[],"date":"Mon, 1 Jan 2099","snippet":"hello","bodyText":"hello there","bodyHtml":null,"attachments":[{"filename":"x.pdf","size":3},{}],"status":"pending","draft":{"to":["t@x"],"subject":"re","body":"b","extra":1},"sentAt":null,"createdAt":"2099-01-01T00:00:01.000Z","updatedAt":"2099-01-01T00:00:01.000Z"}`)
	wantBody(t, c.get("/api/email/inbox/"+acct+"-3").Want(200),
		`{"id":"`+acct+`-3","accountId":"`+acct+`","uid":null,"messageId":null,"subject":null,"fromAddr":null,"toAddrs":[],"ccAddrs":[],"date":null,"snippet":null,"bodyText":null,"bodyHtml":null,"attachments":[],"status":"dismissed","draft":null,"sentAt":null,"createdAt":"2099-01-01T00:00:03.000Z","updatedAt":"2099-01-01T00:00:03.000Z"}`)
	db.exec(`UPDATE inbox_items SET to_addrs = 'not json' WHERE id = ?`, acct+"-3")
	c.get("/api/email/inbox/" + acct + "-3").Want(500)

	ws := wsDial(t, "/ws/threads")

	// route: PUT /api/email/inbox/:id/status
	mark := ws.mark()
	wantBody(t, c.put("/api/email/inbox/"+acct+"-1/status", map[string]any{"status": "dismissed"}).Want(200), `{"id":"`+acct+`-1","status":"dismissed"}`)
	ev := ws.waitFor(mark, 5*time.Second, "inbox_item_updated status", func(m map[string]any) bool {
		return m["type"] == "inbox_item_updated" && dig(m, "data", "id") == acct+"-1"
	})
	if b, _ := json.Marshal(ev["data"]); string(b) != `{"id":"`+acct+`-1","status":"dismissed"}` {
		t.Fatalf("status event %s", b)
	}
	errContains(t, c.put("/api/email/inbox/"+acct+"-1/status", map[string]any{"status": "Done"}).Want(400), "status must be pending|dismissed|done")
	got := c.get("/api/email/inbox/" + acct + "-1").Want(200).Obj()
	if got["status"] != "dismissed" || str(got["updatedAt"]) == "2099-01-01T00:00:01.000Z" || !strings.HasSuffix(str(got["updatedAt"]), "Z") {
		t.Fatalf("after status: %v", got)
	}
	wantBody(t, c.get("/api/email/inbox?accountId="+acct+"&status=pending").Want(200), "[]")

	// route: PUT /api/email/inbox/:id/draft
	for body, msg := range map[string]string{
		`{}`:                                  "draft needs at least one recipient (to)",
		`{"to":" , ;"}`:                       "draft needs at least one recipient (to)",
		`{"to":[1," "]}`:                      "draft needs at least one recipient (to)",
		`{"to":"a@x","subject":" "}`:          "draft needs a subject",
		`{"to":"a@x","subject":"s","body":7}`: "draft needs a body",
		`{"draft":{},"to":"a","subject":"s"}`: "draft needs a body",
	} {
		errContains(t, c.put("/api/email/inbox/"+acct+"-2/draft", json.RawMessage(body)).Want(400), msg)
	}
	errContains(t, c.put("/api/email/inbox/"+uniq("ct-none")+"/draft", json.RawMessage(`{"draft":null}`)).Want(404), "Inbox item not found")
	mark = ws.mark()
	draft := `{"to":["a@x","b@x"],"cc":["c@x"],"subject":" s ","body":"b","inReplyTo":null}`
	wantBody(t, c.put("/api/email/inbox/"+acct+"-2/draft", json.RawMessage(`{"to":" a@x ; b@x,,","cc":["c@x"," ",3],"subject":" s ","body":"b","inReplyTo":5,"x":1}`)).Want(200),
		`{"id":"`+acct+`-2","draft":`+draft+`}`)
	ev = ws.waitFor(mark, 5*time.Second, "inbox_item_updated draft", func(m map[string]any) bool {
		return m["type"] == "inbox_item_updated" && dig(m, "data", "id") == acct+"-2"
	})
	if b, _ := json.Marshal(ev["data"]); string(b) != `{"hasDraft":true,"id":"`+acct+`-2"}` {
		t.Fatalf("draft event %s", b)
	}
	var stored string
	if err := sdb.QueryRow(`SELECT draft FROM inbox_items WHERE id = ?`, acct+"-2").Scan(&stored); err != nil || stored != draft {
		t.Fatalf("stored draft %q %v", stored, err)
	}
	wantBody(t, c.get("/api/email/inbox?accountId="+acct+"&status=done").Want(200),
		`[{"id":"`+acct+`-2","accountId":"`+acct+`","subject":null,"from":null,"date":null,"snippet":null,"status":"done","hasDraft":true,"sentAt":"2099-01-02T00:00:00.000Z","attachmentCount":0}]`)
	mark = ws.mark()
	wantBody(t, c.put("/api/email/inbox/"+acct+"-2/draft", json.RawMessage(`{"draft":null,"to":"x"}`)).Want(200), `{"id":"`+acct+`-2","draft":null}`)
	ws.waitFor(mark, 5*time.Second, "inbox_item_updated clear", func(m map[string]any) bool {
		d, _ := m["data"].(map[string]any)
		_, has := d["draft"]
		return m["type"] == "inbox_item_updated" && dig(m, "data", "id") == acct+"-2" && has && d["draft"] == nil
	})
	if c.get("/api/email/inbox/" + acct + "-2").Want(200).Obj()["draft"] != nil {
		t.Fatalf("draft not cleared")
	}
}

func TestEmailAccountsPendingCount(t *testing.T) {
	c := newClient(t)
	sdb := ctDB(t)
	db := ctDBExec{exec: func(q string, args ...any) { ctExec(t, sdb, q, args...) }}
	a := ctEmailAccount(t, c, nil)
	id := str(a["id"])
	ctInboxItem(t, db, id+"-p1", id, "pending", "2099-01-01T00:00:01.000Z", nil)
	ctInboxItem(t, db, id+"-p2", id, "pending", "2099-01-01T00:00:02.000Z", nil)
	ctInboxItem(t, db, id+"-d", id, "done", "2099-01-01T00:00:03.000Z", nil)
	// route: GET /api/email/accounts
	r := c.get("/api/email/accounts").Want(200)
	var list []json.RawMessage
	if err := json.Unmarshal(r.Body, &list); err != nil {
		t.Fatal(err)
	}
	for _, raw := range list {
		if !strings.Contains(string(raw), `"id":"`+id+`"`) {
			continue
		}
		// Every column but the password, in table order, then pendingCount.
		want := `{"id":"` + id + `","name":` + jsonStr(a["name"]) + `,"email":` + jsonStr(a["email"]) +
			`,"imapHost":"127.0.0.1","imapPort":` + jsonStr(a["imapPort"]) + `,"imapSecure":false,"smtpHost":"127.0.0.1","smtpPort":` + jsonStr(a["smtpPort"]) +
			`,"smtpSecure":false,"username":"ct-user","enabled":false,"notify":true,"lastUid":0,"uidValidity":null,"lastCheckedAt":null,"status":"unknown","statusError":null,"createdAt":` +
			jsonStr(a["createdAt"]) + `,"updatedAt":` + jsonStr(a["updatedAt"]) + `,"pendingCount":2}`
		if string(raw) != want {
			t.Fatalf("listed account:\n got %s\nwant %s", raw, want)
		}
		return
	}
	t.Fatalf("account %s not listed", id)
}

func jsonStr(v any) string { b, _ := json.Marshal(v); return string(b) }
