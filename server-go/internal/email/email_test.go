package email

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE email_accounts (id TEXT PRIMARY KEY, name TEXT NOT NULL, email TEXT NOT NULL, imap_host TEXT NOT NULL, imap_port INTEGER NOT NULL DEFAULT 993, imap_secure INTEGER NOT NULL DEFAULT 1, smtp_host TEXT NOT NULL, smtp_port INTEGER NOT NULL DEFAULT 465, smtp_secure INTEGER NOT NULL DEFAULT 1, username TEXT NOT NULL, password TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1, notify INTEGER NOT NULL DEFAULT 1, last_uid INTEGER NOT NULL DEFAULT 0, uid_validity TEXT, last_checked_at TEXT, status TEXT NOT NULL DEFAULT 'unknown', status_error TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE inbox_items (id TEXT PRIMARY KEY, account_id TEXT NOT NULL, uid INTEGER, message_id TEXT, subject TEXT, from_addr TEXT, to_addrs TEXT, cc_addrs TEXT, date TEXT, snippet TEXT, body_text TEXT, body_html TEXT, attachments TEXT, status TEXT NOT NULL DEFAULT 'pending', draft TEXT, sent_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
`

type event struct {
	typ  string
	data string
}

func setup(t *testing.T) (*sql.DB, *router.Registry, *[]event) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	var evs []event
	(&Service{DB: func() *sql.DB { return db }, ThreadSync: func(_ context.Context, typ string, data any) error {
		evs = append(evs, event{typ, string(jsonx.Marshal(data))})
		return nil
	}}).Register(reg)
	return db, reg, &evs
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func item(t *testing.T, db *sql.DB, id, account, status, created string, cols map[string]any) {
	t.Helper()
	exec(t, db, `INSERT INTO inbox_items (id, account_id, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, id, account, status, created, created)
	for k, v := range cols {
		exec(t, db, `UPDATE inbox_items SET "`+k+`" = ? WHERE id = ?`, v, id)
	}
}

func marshal(v any) string { return string(jsonx.Marshal(v)) }

func TestAccounts(t *testing.T) {
	db, reg, _ := setup(t)
	if got := marshal(routetest.Want(t, reg, "GET", "/api/email/accounts", "", 200)); got != `[]` {
		t.Fatalf("empty: %s", got)
	}
	exec(t, db, `INSERT INTO email_accounts (id, name, email, imap_host, smtp_host, username, password, enabled, created_at, updated_at) VALUES ('em_a', 'A', 'a@x', 'i', 's', 'u', 'secret', 0, '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`)
	exec(t, db, `INSERT INTO email_accounts (id, name, email, imap_host, smtp_host, username, password, created_at, updated_at) VALUES ('em_b', 'B', 'b@x', 'i', 's', 'u', 'secret', '2026-01-02T00:00:00.000Z', '2026-01-02T00:00:00.000Z')`)
	item(t, db, "m1", "em_a", "pending", "2026-01-01T00:00:00.000Z", nil)
	item(t, db, "m2", "em_a", "pending", "2026-01-01T00:00:01.000Z", nil)
	item(t, db, "m3", "em_a", "done", "2026-01-01T00:00:02.000Z", nil)
	got := marshal(routetest.Want(t, reg, "GET", "/api/email/accounts", "", 200))
	want := `[{"id":"em_b","name":"B","email":"b@x","imapHost":"i","imapPort":993,"imapSecure":true,"smtpHost":"s","smtpPort":465,"smtpSecure":true,"username":"u","enabled":true,"notify":true,"lastUid":0,"uidValidity":null,"lastCheckedAt":null,"status":"unknown","statusError":null,"createdAt":"2026-01-02T00:00:00.000Z","updatedAt":"2026-01-02T00:00:00.000Z","pendingCount":0},` +
		`{"id":"em_a","name":"A","email":"a@x","imapHost":"i","imapPort":993,"imapSecure":true,"smtpHost":"s","smtpPort":465,"smtpSecure":true,"username":"u","enabled":false,"notify":true,"lastUid":0,"uidValidity":null,"lastCheckedAt":null,"status":"unknown","statusError":null,"createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-01T00:00:00.000Z","pendingCount":2}]`
	if got != want {
		t.Fatalf("got %s", got)
	}
	exec(t, db, `UPDATE email_accounts SET id = 'constructor' WHERE id = 'em_b'`)
	if _, err := routetest.Do(t, reg, "GET", "/api/email/accounts", ""); err != httpx.ErrDefer {
		t.Fatalf("prototype id: %v", err)
	}
}

func TestInboxList(t *testing.T) {
	db, reg, _ := setup(t)
	item(t, db, "m1", "a", "pending", "2026-01-01T00:00:01.000Z", map[string]any{
		"subject": "S1", "from_addr": "f@x", "attachments": `[{"filename":"x"},{}]`,
		"draft": `{"to":["t@x"],"subject":"re","body":"b","extra":1}`,
	})
	item(t, db, "m2", "a", "done", "2026-01-01T00:00:02.000Z", map[string]any{"attachments": `{}`, "draft": `{"to":"t@x","subject":"s","body":"b"}`, "sent_at": "now"})
	item(t, db, "m3", "b", "pending", "2026-01-01T00:00:03.000Z", map[string]any{"attachments": `not json`, "draft": `[1]`, "uid": 7})
	ids := func(target string) string {
		var out []string
		for _, x := range routetest.Want(t, reg, "GET", target, "", 200).([]any) {
			out = append(out, x.(*jsonx.Object).Val("id").(string))
		}
		return marshal(toAny(out))
	}
	cases := map[string]string{
		"/api/email/inbox":                            `["m3","m2","m1"]`,
		"/api/email/inbox?accountId=a":                `["m2","m1"]`,
		"/api/email/inbox?accountId=":                 `["m3","m2","m1"]`,
		"/api/email/inbox?status=pending":             `["m3","m1"]`,
		"/api/email/inbox?status=archived":            `["m3","m2","m1"]`,
		"/api/email/inbox?status=pending&accountId=a": `["m1"]`,
		"/api/email/inbox?limit=2":                    `["m3","m2"]`,
		"/api/email/inbox?limit=%202%20":              `["m3","m2"]`,
		"/api/email/inbox?limit=0x1":                  `["m3"]`,
		"/api/email/inbox?limit=abc":                  `["m3","m2","m1"]`,
		"/api/email/inbox?limit=0":                    `["m3","m2","m1"]`,
		"/api/email/inbox?limit=-1":                   `["m3","m2","m1"]`,
		"/api/email/inbox?limit=2.0":                  `["m3","m2"]`,
	}
	for target, want := range cases {
		if got := ids(target); got != want {
			t.Errorf("%s: got %s want %s", target, got, want)
		}
	}
	got := marshal(routetest.Want(t, reg, "GET", "/api/email/inbox?accountId=a", "", 200))
	want := `[{"id":"m2","accountId":"a","subject":null,"from":null,"date":null,"snippet":null,"status":"done","hasDraft":false,"sentAt":"now","attachmentCount":0},` +
		`{"id":"m1","accountId":"a","subject":"S1","from":"f@x","date":null,"snippet":null,"status":"pending","hasDraft":true,"sentAt":null,"attachmentCount":2}]`
	if got != want {
		t.Fatalf("got %s", got)
	}
	for _, target := range []string{"/api/email/inbox?limit=2.5", "/api/email/inbox?limit=Infinity", "/api/email/inbox?status=a&status=b", "/api/email/inbox?a;b"} {
		if _, err := routetest.Do(t, reg, "GET", target, ""); err != httpx.ErrDefer {
			t.Errorf("%s: %v", target, err)
		}
	}
}

func toAny(ss []string) []any {
	out := []any{}
	for _, s := range ss {
		out = append(out, s)
	}
	return out
}

func TestInboxItem(t *testing.T) {
	db, reg, _ := setup(t)
	item(t, db, "m1", "a", "pending", "2026-01-01T00:00:01.000Z", map[string]any{
		"uid": 5, "subject": "S", "to_addrs": `["a@x"]`, "cc_addrs": "", "attachments": `[{"filename":"f"}]`,
		"draft": `{"to":[],"subject":"s","body":"b","inReplyTo":null}`,
	})
	got := marshal(routetest.Obj(t, reg, "GET", "/api/email/inbox/m1", "", 200))
	want := `{"id":"m1","accountId":"a","uid":5,"messageId":null,"subject":"S","fromAddr":null,"toAddrs":["a@x"],"ccAddrs":[],"date":null,"snippet":null,"bodyText":null,"bodyHtml":null,"attachments":[{"filename":"f"}],"status":"pending","draft":{"to":[],"subject":"s","body":"b","inReplyTo":null},"sentAt":null,"createdAt":"2026-01-01T00:00:01.000Z","updatedAt":"2026-01-01T00:00:01.000Z"}`
	if got != want {
		t.Fatalf("got %s", got)
	}
	if o := routetest.Obj(t, reg, "GET", "/api/email/inbox/nope", "", 404); marshal(o) != `{"error":"Inbox item not found"}` {
		t.Fatalf("404: %s", marshal(o))
	}
	exec(t, db, `UPDATE inbox_items SET cc_addrs = 'bad'`)
	if _, err := routetest.Do(t, reg, "GET", "/api/email/inbox/m1", ""); err != httpx.ErrDefer {
		t.Fatalf("unparsable cc: %v", err)
	}
	exec(t, db, `UPDATE inbox_items SET cc_addrs = NULL, to_addrs = '["\ud800"]'`)
	if _, err := routetest.Do(t, reg, "GET", "/api/email/inbox/m1", ""); err != httpx.ErrDefer {
		t.Fatalf("lone surrogate: %v", err)
	}
}

func TestInboxStatus(t *testing.T) {
	db, reg, evs := setup(t)
	item(t, db, "m1", "a", "pending", "2026-01-01T00:00:01.000Z", nil)
	if o := routetest.Obj(t, reg, "PUT", "/api/email/inbox/m1/status", `{"status":"archived"}`, 400); marshal(o) != `{"error":"status must be pending|dismissed|done"}` {
		t.Fatalf("400: %s", marshal(o))
	}
	routetest.Obj(t, reg, "PUT", "/api/email/inbox/nope/status", `{"status":"done"}`, 404)
	if o := routetest.Obj(t, reg, "PUT", "/api/email/inbox/m1/status", `{"status":"dismissed"}`, 200); marshal(o) != `{"id":"m1","status":"dismissed"}` {
		t.Fatalf("200: %s", marshal(o))
	}
	var st, up string
	if err := db.QueryRow(`SELECT status, updated_at FROM inbox_items`).Scan(&st, &up); err != nil || st != "dismissed" || up == "2026-01-01T00:00:01.000Z" {
		t.Fatalf("row: %s %s %v", st, up, err)
	}
	if len(*evs) != 1 || (*evs)[0] != (event{"inbox_item_updated", `{"id":"m1","status":"dismissed"}`}) {
		t.Fatalf("events: %v", *evs)
	}
	if _, err := routetest.Do(t, reg, "PUT", "/api/email/inbox/m1/status", `["x"]`); err != httpx.ErrDefer {
		t.Fatalf("array body: %v", err)
	}
}

func TestInboxDraft(t *testing.T) {
	db, reg, evs := setup(t)
	item(t, db, "m1", "a", "pending", "2026-01-01T00:00:01.000Z", nil)
	routetest.Obj(t, reg, "PUT", "/api/email/inbox/nope/draft", `{"to":"a@x","subject":"s","body":"b"}`, 404)
	routetest.Obj(t, reg, "PUT", "/api/email/inbox/nope/draft", `{}`, 404)
	for body, msg := range map[string]string{
		`{}`:                                  "draft needs at least one recipient (to)",
		`{"to":" , ;"}`:                       "draft needs at least one recipient (to)",
		`{"to":[1," "]}`:                      "draft needs at least one recipient (to)",
		`{"to":"a@x","subject":" "}`:          "draft needs a subject",
		`{"to":"a@x","subject":"s","body":7}`: "draft needs a body",
		`{"draft":{},"to":"a","subject":"s"}`: "draft needs a body",
	} {
		if o := routetest.Obj(t, reg, "PUT", "/api/email/inbox/m1/draft", body, 400); str(o.Val("error")) != msg {
			t.Errorf("%s: %s", body, marshal(o))
		}
	}
	if len(*evs) != 0 {
		t.Fatalf("events after 400s: %v", *evs)
	}
	o := routetest.Obj(t, reg, "PUT", "/api/email/inbox/m1/draft", `{"to":" a@x ; b@x,,","cc":["c@x"," ",3],"subject":" s ","body":"b","inReplyTo":5,"x":1}`, 200)
	draft := `{"to":["a@x","b@x"],"cc":["c@x"],"subject":" s ","body":"b","inReplyTo":null}`
	if marshal(o) != `{"id":"m1","draft":`+draft+`}` {
		t.Fatalf("200: %s", marshal(o))
	}
	var stored sql.NullString
	db.QueryRow(`SELECT draft FROM inbox_items`).Scan(&stored) //nolint:errcheck
	if stored.String != draft {
		t.Fatalf("stored %q", stored.String)
	}
	if o := routetest.Obj(t, reg, "PUT", "/api/email/inbox/m1/draft", `{"draft":null}`, 200); marshal(o) != `{"id":"m1","draft":null}` {
		t.Fatalf("clear: %s", marshal(o))
	}
	db.QueryRow(`SELECT draft FROM inbox_items`).Scan(&stored) //nolint:errcheck
	if stored.Valid {
		t.Fatalf("draft not cleared: %q", stored.String)
	}
	want := []event{{"inbox_item_updated", `{"id":"m1","hasDraft":true}`}, {"inbox_item_updated", `{"id":"m1","draft":null}`}}
	if len(*evs) != 2 || (*evs)[0] != want[0] || (*evs)[1] != want[1] {
		t.Fatalf("events: %v", *evs)
	}
}

func str(v any) string { s, _ := v.(string); return s }
