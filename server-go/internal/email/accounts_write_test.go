package email

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func setupWrites(t *testing.T) (*sql.DB, *router.Registry, *int) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	syncs := 0
	(&Service{DB: func() *sql.DB { return db }, SyncRunners: func(context.Context) error { syncs++; return nil },
		ThreadSync: func(context.Context, string, any) error { return nil }}).Register(reg)
	return db, reg, &syncs
}

var stamp = regexp.MustCompile(`"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z"`)

func TestAccountWrites(t *testing.T) {
	db, reg, syncs := setupWrites(t)
	full := `"email":" a@x ","imapHost":" i ","smtpHost":"s","username":" u ","password":" p "`
	for _, c := range []struct{ body, field string }{
		{`{}`, "email"},
		{`{"email":"  ","imapHost":"i"}`, "email"},
		{`{"email":"a","imapHost":1}`, "imapHost"},
		{`{"email":"a","imapHost":"i","smtpHost":"s","username":"u","password":"\u00a0"}`, "password"},
	} {
		if got := marshal(routetest.Want(t, reg, "POST", "/api/email/accounts", c.body, 400)); got != `{"error":"`+c.field+` is required"}` {
			t.Fatal(c.body, got)
		}
	}
	if *syncs != 0 {
		t.Fatal("a 400 synced")
	}

	a := routetest.Obj(t, reg, "POST", "/api/email/accounts", `{`+full+`,"imapPort":"994","smtpPort":null,"imapSecure":0,"smtpSecure":false,"enabled":false,"notify":false,"status":"x"}`, 200)
	id, _ := a.Val("id").(string)
	if !regexp.MustCompile(`^em_[0-9a-z]{8}$`).MatchString(id) {
		t.Fatalf("id %q", id)
	}
	got := stamp.ReplaceAllString(marshal(a), `"T"`)
	want := `{"id":"` + id + `","name":"a@x","email":"a@x","imapHost":"i","imapPort":994,"imapSecure":true,"smtpHost":"s","smtpPort":465,"smtpSecure":false,` +
		`"username":"u","enabled":false,"notify":true,"lastUid":0,"uidValidity":null,"lastCheckedAt":null,"status":"unknown","statusError":null,"createdAt":"T","updatedAt":"T"}`
	if got != want {
		t.Fatalf("create\n got %s\nwant %s", got, want)
	}
	var pw string
	if err := db.QueryRow(`SELECT password FROM email_accounts WHERE id = ?`, id).Scan(&pw); err != nil || pw != " p " {
		t.Fatalf("password %q %v", pw, err)
	}
	if *syncs != 1 {
		t.Fatalf("syncs %d", *syncs)
	}
	b := routetest.Obj(t, reg, "POST", "/api/email/accounts", `{`+full+`,"name":" N ","imapPort":-1,"smtpPort":true}`, 200)
	if b.Val("name") != "N" || b.Val("imapPort") != -1.0 || b.Val("smtpPort") != 1.0 || b.Val("enabled") != true {
		t.Fatalf("create b: %s", marshal(b))
	}

	// PUT: id/createdAt/lastUid/uidValidity and an empty password are
	// dropped; unknown keys are ignored; updatedAt is always now.
	created := a.Val("createdAt")
	exec(t, db, `UPDATE email_accounts SET updated_at = 'old' WHERE id = ?`, id)
	u := routetest.Obj(t, reg, "PUT", "/api/email/accounts/"+id, `{"id":"x","createdAt":"c","lastUid":5,"uidValidity":"v","password":"","updatedAt":"u","name":"R","enabled":"yes","status":"error","statusError":null,"junk":{}}`, 200)
	if u.Val("id") != id || u.Val("createdAt") != created || u.Val("lastUid") != 0.0 || u.Val("name") != "R" || u.Val("enabled") != true ||
		u.Val("status") != "error" || u.Has("password") || u.Val("updatedAt") == "old" || u.Val("updatedAt") == "u" {
		t.Fatalf("update: %s", marshal(u))
	}
	if err := db.QueryRow(`SELECT password FROM email_accounts WHERE id = ?`, id).Scan(&pw); err != nil || pw != " p " {
		t.Fatalf("password after PUT %q %v", pw, err)
	}
	routetest.Obj(t, reg, "PUT", "/api/email/accounts/"+id, `{"password":"new"}`, 200)
	if err := db.QueryRow(`SELECT password FROM email_accounts WHERE id = ?`, id).Scan(&pw); err != nil || pw != "new" {
		t.Fatalf("password %q %v", pw, err)
	}
	if got := marshal(routetest.Want(t, reg, "PUT", "/api/email/accounts/em_none", `{"name":"x"}`, 404)); got != `{"error":"Account not found"}` {
		t.Fatal(got)
	}
	if *syncs != 4 {
		t.Fatalf("syncs %d (a 404 PUT does not sync)", *syncs)
	}

	// DELETE: the account's inbox items go first; a miss still syncs.
	item(t, db, "m1", id, "pending", "2026-01-01T00:00:00.000Z", nil)
	item(t, db, "m2", "other", "pending", "2026-01-01T00:00:00.000Z", nil)
	if got := marshal(routetest.Want(t, reg, "DELETE", "/api/email/accounts/"+id, "", 200)); got != `{"success":true}` {
		t.Fatal(got)
	}
	var n int
	_ = db.QueryRow(`SELECT count(*) FROM inbox_items`).Scan(&n)
	if n != 1 {
		t.Fatalf("inbox items left %d", n)
	}
	if got := marshal(routetest.Want(t, reg, "DELETE", "/api/email/accounts/"+id, "", 404)); got != `{"error":"Account not found"}` {
		t.Fatal(got)
	}
	if *syncs != 6 {
		t.Fatalf("syncs %d", *syncs)
	}
}

func TestAccountWriteDefers(t *testing.T) {
	db, reg, syncs := setupWrites(t)
	full := `"email":"a","imapHost":"i","smtpHost":"s","username":"u","password":"p"`
	exec(t, db, `INSERT INTO email_accounts (id, name, email, imap_host, smtp_host, username, password, created_at, updated_at) VALUES ('em_a', 'A', 'a@x', 'i', 's', 'u', 'secret', 'c', 'c')`)
	for _, c := range []struct{ method, target, body string }{
		{"POST", "/api/email/accounts", `[]`},
		{"POST", "/api/email/accounts", `{` + full + `,"name":"\ud800"}`},
		{"POST", "/api/email/accounts", `{` + full + `,"imapPort":1.5}`},
		{"POST", "/api/email/accounts", `{` + full + `,"imapPort":1e300}`},
		{"POST", "/api/email/accounts", `{` + full + `,"imapPort":"Infinity"}`},
		{"POST", "/api/email/accounts", `{` + full + `,"smtpPort":[5]}`},
		{"PUT", "/api/email/accounts/em_a", `"x"`},
		{"PUT", "/api/email/accounts/em_a", `{"name":null}`},
		{"PUT", "/api/email/accounts/em_a", `{"name":5}`},
		{"PUT", "/api/email/accounts/em_a", `{"imapPort":"993"}`},
		{"PUT", "/api/email/accounts/em_a", `{"password":0}`},
		{"PUT", "/api/email/accounts/em_a", `{"statusError":{}}`},
	} {
		if _, err := routetest.Do(t, reg, c.method, c.target, c.body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s %s: err %v, want defer", c.method, c.body, err)
		}
	}
	// No bridge: Node's.
	noSync := router.New("")
	(&Service{DB: func() *sql.DB { return db }}).Register(noSync)
	for _, m := range []string{"POST", "PUT", "DELETE"} {
		target := "/api/email/accounts"
		if m != "POST" {
			target += "/em_a"
		}
		if _, err := routetest.Do(t, noSync, m, target, `{`+full+`}`); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s without bridge: %v", m, err)
		}
	}
	if *syncs != 0 {
		t.Fatalf("a deferred write synced")
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM email_accounts WHERE id = 'em_a'`).Scan(&name); err != nil || name != "A" {
		t.Fatalf("row changed: %q %v", name, err)
	}
}
