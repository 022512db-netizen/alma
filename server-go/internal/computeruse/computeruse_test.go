package computeruse

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `CREATE TABLE computer_use_app_approvals (bundle_id TEXT PRIMARY KEY, app_name TEXT, approved_at TEXT, revoked_at TEXT, use_count INTEGER NOT NULL DEFAULT 0, last_used_at TEXT);
CREATE TABLE computer_use_action_log (id INTEGER PRIMARY KEY AUTOINCREMENT, logged_at TEXT NOT NULL, tool_name TEXT NOT NULL, bundle_id TEXT, pid INTEGER, args_json TEXT NOT NULL, duration_ms INTEGER NOT NULL, screenshot_sha TEXT, error_code TEXT);`

func setup(t *testing.T, settings string) (*router.Registry, *sql.DB, *string) {
	db := routetest.DB(t, schema)
	st := settings
	s := &Service{DB: func() *sql.DB { return db }, Settings: func(context.Context) (*jsonx.Object, error) {
		if st == "" {
			return nil, nil
		}
		v, _ := jsonx.Parse([]byte(st))
		o, _ := jsonx.AsObject(v)
		return o, nil
	}}
	reg := router.New("")
	s.Register(reg)
	return reg, db, &st
}

func js(v any) string { return jsonx.MarshalString(v) }

func deferred(t *testing.T, reg *router.Registry, method, target, body string) {
	t.Helper()
	if _, err := routetest.Do(t, reg, method, target, body); !errors.Is(err, httpx.ErrDefer) {
		t.Errorf("%s %s %s: %v, want defer", method, target, body, err)
	}
}

func TestB68Approvals(t *testing.T) {
	reg, db, _ := setup(t, "")
	if g := js(routetest.Obj(t, reg, "GET", "/api/computer-use/approvals", "", 200)); g != `{"approvals":[]}` {
		t.Fatal(g)
	}
	if g := js(routetest.Obj(t, reg, "POST", "/api/computer-use/approvals", `{"bundle_id":""}`, 400)); g != `{"error":"bundle_id required"}` {
		t.Fatal(g)
	}
	routetest.Obj(t, reg, "POST", "/api/computer-use/approvals", "", 400)
	if g := js(routetest.Obj(t, reg, "POST", "/api/computer-use/approvals", `{"bundle_id":"com.a","app_name":"A"}`, 200)); g != `{"approved":true,"bundle_id":"com.a"}` {
		t.Fatal(g)
	}
	routetest.Obj(t, reg, "DELETE", "/api/computer-use/approvals/com.a", "", 200)
	// Re-approval clears the revoke and keeps the name.
	routetest.Obj(t, reg, "POST", "/api/computer-use/approvals", `{"bundle_id":"com.a"}`, 200)
	l := routetest.Obj(t, reg, "GET", "/api/computer-use/approvals", "", 200).Val("approvals").([]any)
	a := l[0].(*jsonx.Object)
	if len(l) != 1 || a.Val("appName") != "A" || a.Val("revokedAt") != nil || a.Val("useCount") != 0.0 {
		t.Fatal(js(l))
	}
	if g := js(routetest.Obj(t, reg, "DELETE", "/api/computer-use/approvals/none", "", 200)); g != `{"revoked":true,"bundle_id":"none"}` {
		t.Fatal(g)
	}
	for _, b := range []string{`{"bundle_id":5}`, `{"bundle_id":"x","app_name":3}`, `[1]`} {
		deferred(t, reg, "POST", "/api/computer-use/approvals", b)
	}
	db.Exec(`INSERT INTO computer_use_app_approvals (bundle_id, app_name) VALUES ('blob', x'00')`)
	deferred(t, reg, "GET", "/api/computer-use/approvals", "")
}

func TestB68CheckApproval(t *testing.T) {
	reg, _, st := setup(t, "")
	if g := js(routetest.Obj(t, reg, "GET", "/api/computer-use/check_approval", "", 400)); g != `{"error":"bundle required"}` {
		t.Fatal(g)
	}
	if g := js(routetest.Obj(t, reg, "GET", "/api/computer-use/check_approval?bundle=com.b&app_name=B", "", 200)); g != `{"approved":true,"auto_approved":true,"strict_mode":false}` {
		t.Fatal(g)
	}
	if g := js(routetest.Obj(t, reg, "GET", "/api/computer-use/check_approval?bundle=com.b", "", 200)); g != `{"approved":true,"strict_mode":false}` {
		t.Fatal(g)
	}
	*st = `{"computerUseStrictApproval":true}`
	if g := js(routetest.Obj(t, reg, "GET", "/api/computer-use/check_approval?bundle=com.b", "", 200)); g != `{"approved":true,"strict_mode":true}` {
		t.Fatal(g)
	}
	if g := js(routetest.Obj(t, reg, "GET", "/api/computer-use/check_approval?bundle=com.c", "", 200)); g != `{"approved":false,"strict_mode":true}` {
		t.Fatal(g)
	}
	routetest.Obj(t, reg, "DELETE", "/api/computer-use/approvals/com.b", "", 200)
	if g := js(routetest.Obj(t, reg, "GET", "/api/computer-use/check_approval?bundle=com.b", "", 200)); g != `{"approved":false,"strict_mode":true}` {
		t.Fatal(g)
	}
	l := routetest.Obj(t, reg, "GET", "/api/computer-use/approvals", "", 200).Val("approvals").([]any)
	b := l[0].(*jsonx.Object)
	if len(l) != 1 || b.Val("appName") != "B" || b.Val("useCount") != 3.0 || b.Val("lastUsedAt") == nil {
		t.Fatal(js(l))
	}
	deferred(t, reg, "GET", "/api/computer-use/check_approval?bundle=a&bundle=b", "")
}

func TestB68ActionLog(t *testing.T) {
	reg, db, st := setup(t, "")
	if g := js(routetest.Obj(t, reg, "POST", "/api/computer-use/action_log", `{"tool_name":"click","args":{}}`, 200)); g != `{"logged":false,"reason":"logging_disabled"}` {
		t.Fatal(g)
	}
	*st = `{"computerUseActionLogging":true}`
	for _, b := range []string{
		`{"tool_name":"click","args":{"x":1,"s":"é"},"bundle_id":"com.a","pid":42,"duration_ms":7,"screenshot_sha":"ab","error_code":null}`,
		`{"tool_name":"type","args":null}`,
		`{"tool_name":"snap","args":[1,"2"],"pid":null}`,
	} {
		if g := js(routetest.Obj(t, reg, "POST", "/api/computer-use/action_log", b, 200)); g != `{"logged":true}` {
			t.Fatal(g)
		}
	}
	e := routetest.Obj(t, reg, "GET", "/api/computer-use/action_log", "", 200).Val("entries").([]any)
	got := js(e)
	for _, want := range []string{`"toolName":"snap","bundleId":null,"pid":null,"args":[1,"2"],"durationMs":0`, `"toolName":"type","bundleId":null,"pid":null,"args":null`, `"bundleId":"com.a","pid":42,"args":{"x":1,"s":"é"},"durationMs":7,"screenshotSha":"ab","errorCode":null`} {
		if !strings.Contains(got, want) {
			t.Errorf("%s: no %s", got, want)
		}
	}
	if len(e) != 3 || e[0].(*jsonx.Object).Val("id") != 3.0 {
		t.Fatal(got)
	}
	for q, n := range map[string]int{"?limit=2": 2, "?limit=0": 3, "?limit=abc": 3, "?limit=-1": 3, "?limit=Infinity": 3, "?limit=%201%20": 1} {
		if l := routetest.Obj(t, reg, "GET", "/api/computer-use/action_log"+q, "", 200).Val("entries").([]any); len(l) != n {
			t.Errorf("%s: %d, want %d", q, len(l), n)
		}
	}
	for _, q := range []string{"?limit=1.5", "?limit=-Infinity", "?limit=1&limit=2"} {
		deferred(t, reg, "GET", "/api/computer-use/action_log"+q, "")
	}
	for _, b := range []string{`{"args":{}}`, `{"tool_name":"x"}`, `{"tool_name":"x","args":1,"pid":1.5}`, `{"tool_name":"x","args":1,"pid":"1"}`, `{"tool_name":"x","args":1,"bundle_id":true}`, `{"tool_name":"x","args":1,"duration_ms":"5"}`} {
		deferred(t, reg, "POST", "/api/computer-use/action_log", b)
	}
	db.Exec(`UPDATE computer_use_action_log SET args_json = '' WHERE id = 1`)
	if a := routetest.Obj(t, reg, "GET", "/api/computer-use/action_log", "", 200).Val("entries").([]any)[2].(*jsonx.Object).Val("args"); a != nil {
		t.Fatal(a)
	}
	db.Exec(`UPDATE computer_use_action_log SET args_json = '{bad' WHERE id = 1`)
	deferred(t, reg, "GET", "/api/computer-use/action_log", "")
	*st = `{"computerUseActionLogging":"yes"}`
	routetest.Obj(t, reg, "POST", "/api/computer-use/action_log", `{}`, 200)
}

func TestB68NoDB(t *testing.T) {
	s := &Service{DB: func() *sql.DB { return nil }}
	reg := router.New("")
	s.Register(reg)
	deferred(t, reg, "GET", "/api/computer-use/approvals", "")
}
