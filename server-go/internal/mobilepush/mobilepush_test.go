package mobilepush

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE mobile_push_devices (
    token TEXT PRIMARY KEY,
    platform TEXT NOT NULL DEFAULT 'ios',
    environment TEXT NOT NULL DEFAULT 'production',
    device_name TEXT,
    app_version TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    device_id TEXT,
    notify_prefs TEXT
);
CREATE TABLE mobile_revoked_devices (key TEXT PRIMARY KEY, device_name TEXT, revoked_at TEXT NOT NULL);
`

var (
	tokA = strings.Repeat("a", 64)
	tokB = strings.Repeat("b", 64)
	tokC = strings.Repeat("c", 64)
	fcm  = "cXyZ12_-:APA91b" + strings.Repeat("Ab9", 45)
)

type fixture struct {
	db     *sql.DB
	reg    *router.Registry
	st     *Status
	calls  *int
	now    *string
	errSet *error
}

func setup(t *testing.T) fixture {
	t.Helper()
	db := routetest.DB(t, schema)
	st := &Status{Ready: true}
	calls := 0
	now := "2026-09-21T10:00:00.000Z"
	var bridgeErr error
	reg := router.New("")
	(&Service{
		DB:     func() *sql.DB { return db },
		Status: func(context.Context) (Status, error) { calls++; return *st, bridgeErr },
		Now:    func() string { return now },
	}).Register(reg)
	return fixture{db, reg, st, &calls, &now, &bridgeErr}
}

func marshal(v any) string { return string(jsonx.Marshal(v)) }

func (f fixture) want(t *testing.T, method, target, body string, code int, want string) {
	t.Helper()
	if got := marshal(routetest.Want(t, f.reg, method, target, body, code)); got != want {
		t.Fatalf("%s %s %s\n got %s\nwant %s", method, target, body, got, want)
	}
}

func (f fixture) rows(t *testing.T) string {
	t.Helper()
	rows, err := f.db.Query(`SELECT token, platform, environment, IFNULL(device_id, '-'), IFNULL(device_name, '-'), IFNULL(app_version, '-'), created_at, updated_at FROM mobile_push_devices ORDER BY created_at, token`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c [8]string
		if err := rows.Scan(&c[0], &c[1], &c[2], &c[3], &c[4], &c[5], &c[6], &c[7]); err != nil {
			t.Fatal(err)
		}
		c[0] = c[0][:2]
		out = append(out, strings.Join(c[:], " "))
	}
	return strings.Join(out, "\n")
}

func TestRegister(t *testing.T) {
	f := setup(t)
	const post = "/api/mobile/push-devices"
	f.want(t, "POST", post, `{"token":"`+tokA+`","platform":null}`, 400, `{"error":"Unsupported platform"}`)
	f.want(t, "POST", post, `{"token":"`+tokA+`","platform":"windows"}`, 400, `{"error":"Unsupported platform"}`)
	f.want(t, "POST", post, `{}`, 400, `{"error":"Invalid device token"}`)
	f.want(t, "POST", post, `{"token":"`+strings.ToUpper(tokA)+`"}`, 400, `{"error":"Invalid device token"}`)
	f.want(t, "POST", post, `{"token":"`+tokA+`","platform":"android"}`, 400, `{"error":"Invalid device token"}`)
	f.want(t, "POST", post, `{"token":"`+fcm+`"}`, 400, `{"error":"Invalid device token"}`)
	if got := f.rows(t); got != "" {
		t.Fatal("a 400 wrote", got)
	}

	f.want(t, "POST", post, `{"token":"`+tokA+`","environment":"development","deviceName":"  My\t\n iPhone  ","appVersion":"1.0"}`, 200,
		`{"ok":true,"environment":"development","pushCapable":false}`)
	// Re-register: name/version kept, createdAt kept, environment reset.
	*f.now = "2026-09-21T11:00:00.000Z"
	f.st.PushCapable = true
	f.want(t, "POST", post, `{"token":"`+tokA+`","environment":"staging","deviceName":"   "}`, 200, `{"ok":true,"environment":"production","pushCapable":true}`)
	if got, want := f.rows(t), "aa ios production - - 1.0 2026-09-21T10:00:00.000Z 2026-09-21T11:00:00.000Z"; got != want {
		t.Fatalf("rows\n got %s\nwant %s", got, want)
	}
	f.want(t, "POST", post, `{"token":"`+tokA+`","deviceName":"My iPhone"}`, 200, `{"ok":true,"environment":"production","pushCapable":true}`)

	// A phone that sends an id replaces its legacy row (same name, no id)
	// and keeps the oldest createdAt; the id may come from the header.
	*f.now = "2026-09-22T00:00:00.000Z"
	f.want(t, "POST", post, `{"token":"`+tokB+`","deviceName":"My iPhone","deviceId":null}`, 200, `{"ok":true,"environment":"production","pushCapable":true}`)
	if got := f.rows(t); !strings.Contains(got, "aa ") || !strings.Contains(got, "bb ") {
		t.Fatalf("no id, no supersede:\n%s", got)
	}
	req := httptest.NewRequest("POST", post, strings.NewReader(`{"token":"`+tokC+`","deviceName":"My iPhone","platform":"ios"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Alma-Device", "phone-0001")
	w := httptest.NewRecorder()
	b, over, _ := httpx.ReadBody(req, httpx.BodyLimit)
	if err := f.reg.Lookup(req).Handler(w, req, b, over); err != nil || w.Code != 200 {
		t.Fatalf("header id: %v %d", err, w.Code)
	}
	if got, want := f.rows(t), "cc ios production phone-0001 My iPhone - 2026-09-21T10:00:00.000Z 2026-09-22T00:00:00.000Z"; got != want {
		t.Fatalf("rows\n got %s\nwant %s", got, want)
	}
	// Android keeps its token's case and platform.
	f.want(t, "POST", post, `{"token":"`+fcm+`","platform":"android","appVersion":"`+strings.Repeat("x", 50)+`"}`, 200, `{"ok":true,"environment":"production","pushCapable":true}`)
	var plat, ver string
	if err := f.db.QueryRow(`SELECT platform, app_version FROM mobile_push_devices WHERE token = ?`, fcm).Scan(&plat, &ver); err != nil || plat != "android" || ver != strings.Repeat("x", 39)+"…" {
		t.Fatalf("android row %q %q %v", plat, ver, err)
	}

	// GET: token cut to 8, the row's platform, in createdAt order.
	f.want(t, "GET", post, "", 200, `{"devices":[`+
		`{"token":"cccccccc","platform":"ios","environment":"production","deviceId":"phone-0001","deviceName":"My iPhone","appVersion":null,"createdAt":"2026-09-21T10:00:00.000Z","updatedAt":"2026-09-22T00:00:00.000Z"},`+
		`{"token":"cXyZ12_-","platform":"android","environment":"production","deviceId":null,"deviceName":null,"appVersion":"`+strings.Repeat("x", 39)+`…","createdAt":"2026-09-22T00:00:00.000Z","updatedAt":"2026-09-22T00:00:00.000Z"}],"pushCapable":true}`)

	// Revoked (by Node): the device id and the token key.
	if _, err := f.db.Exec(`INSERT INTO mobile_revoked_devices VALUES ('device:phone-0002', NULL, 'x'), ('token:` + tokA + `', NULL, 'x')`); err != nil {
		t.Fatal(err)
	}
	f.want(t, "POST", post, `{"token":"`+tokB+`","deviceId":"phone-0002"}`, 403, `{"error":"device_revoked"}`)
	f.want(t, "POST", post, `{"token":"`+tokA+`"}`, 403, `{"error":"device_revoked"}`)

	// DELETE: normalised (APNs hex lowercased), removed only when present.
	f.want(t, "DELETE", post+"/"+strings.ToUpper(tokC), "", 200, `{"ok":true,"removed":true}`)
	f.want(t, "DELETE", post+"/"+tokC, "", 200, `{"ok":true,"removed":false}`)
	f.want(t, "DELETE", post+"/junk", "", 200, `{"ok":true,"removed":false}`)
	f.want(t, "DELETE", post+"/"+fcm, "", 200, `{"ok":true,"removed":true}`)
}

// An Android phone's row was listed (and sent through APNs) as 'ios' —
// Discord fengweilin. A row whose column says 'ios' but whose token can
// only be FCM is Android too.
func TestStoredPlatform(t *testing.T) {
	f := setup(t)
	if _, err := f.db.Exec(`INSERT INTO mobile_push_devices (token, platform, device_name, created_at, updated_at) VALUES (?, 'android', 'A', 'x', 'x'), (?, 'ios', 'B', 'y', 'y'), (?, 'ios', 'C', 'z', 'z')`,
		fcm, fcm+"Z", tokA); err != nil {
		t.Fatal(err)
	}
	all, err := devices(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range all {
		got = append(got, *d.deviceName+"="+d.platform)
	}
	if strings.Join(got, ",") != "A=android,B=android,C=ios" {
		t.Fatalf("platforms %v", got)
	}
}

func TestClamp(t *testing.T) {
	for _, c := range []struct {
		in   string
		max  int
		want string
		ok   bool
	}{
		{"  a 　 b c  ", 80, "a b c", true},
		{"abcdef", 4, "abc…", true},
		{"ab   cdef", 4, "ab…", true},
		{"a😀b", 3, "", false},
		{"😀😀", 4, "😀😀", true},
		{"x😀😀", 4, "x😀…", true},
		{"😀😀x", 4, "", false},
		{"a😀bc", 3, "", false},
	} {
		got, ok := clamp(c.in, c.max)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("clamp(%q, %d) = %q %v, want %q %v", c.in, c.max, got, ok, c.want, c.ok)
		}
	}
}

func TestDefers(t *testing.T) {
	f := setup(t)
	const post = "/api/mobile/push-devices"
	isDefer := func(method, target, body string) {
		t.Helper()
		if _, err := routetest.Do(t, f.reg, method, target, body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s %s %s: %v, want defer", method, target, body, err)
		}
	}
	for _, b := range []string{`[]`, `"x"`, `{"token":"` + tokA + `","deviceName":"\ud800"}`, `{"token":"` + tokA + `","deviceName":"` + strings.Repeat("x", 78) + `😀y"}`} {
		isDefer("POST", post, b)
	}
	isDefer("DELETE", post+"/%C3%A9", "")
	// Not ready, or no bridge: Node answers.
	f.st.Ready = false
	isDefer("GET", post, "")
	isDefer("POST", post, `{"token":"`+tokA+`"}`)
	isDefer("DELETE", post+"/"+tokA, "")
	f.st.Ready = true
	*f.errSet = errors.New("down")
	isDefer("GET", post, "")
	isDefer("POST", post, `{"token":"`+tokA+`"}`)
	*f.errSet = nil
	// Rows Node would read differently.
	if _, err := f.db.Exec(`INSERT INTO mobile_push_devices (token, device_name, created_at, updated_at) VALUES ('x', x'41', 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	isDefer("GET", post, "")
	isDefer("POST", post, `{"token":"`+tokA+`"}`)
	if _, err := f.db.Exec(`UPDATE mobile_push_devices SET device_name = NULL, token = 'é'`); err != nil {
		t.Fatal(err)
	}
	isDefer("GET", post, "")
	if got := f.rows(t); strings.Contains(got, "aa") {
		t.Fatal("a deferred request wrote")
	}
}
