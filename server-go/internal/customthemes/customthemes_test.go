package customthemes

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/wshub"
)

const schema = `CREATE TABLE custom_themes (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, display_name TEXT NOT NULL, type TEXT NOT NULL CHECK(type IN ('dark', 'light')), base_30 TEXT NOT NULL, base_16 TEXT NOT NULL, based_on TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`

func dial(t *testing.T, ch *wshub.Channel) *websocket.Conn {
	t.Helper()
	srv := httptest.NewServer(ch)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	for i := 0; i < 100 && ch.Clients() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	return c
}

func next(t *testing.T, c *websocket.Conn) *jsonx.Object {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, m, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse(m)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsonx.Object)
}

func TestCustomThemesFlow(t *testing.T) {
	db := routetest.DB(t, schema)
	ch := &wshub.Channel{Name: "settings"}
	reg := router.New("")
	Register(reg, func() *sql.DB { return db }, ch)
	c := dial(t, ch)
	expect := func() {
		t.Helper()
		m := next(t, c)
		if strings.Join(m.Keys(), ",") != "type,data,timestamp" || m.Val("type") != "custom_themes_updated" || m.Val("data") != nil {
			t.Fatalf("broadcast = %s", jsonx.Marshal(m))
		}
	}

	routetest.Want(t, reg, "POST", "/api/custom-themes", `{"name":"x"}`, 400)
	if e := routetest.Obj(t, reg, "POST", "/api/custom-themes", `{"name":"x","displayName":"X","type":"blue","base30":{},"base16":{}}`, 400); e.Val("error") != `type must be "dark" or "light"` {
		t.Fatalf("error = %v", e.Val("error"))
	}
	a := routetest.Obj(t, reg, "POST", "/api/custom-themes", `{"name":"x","displayName":"X","type":"dark","base30":{"white":"#fff","1":"a"},"base16":{"base00":"#000"}}`, 201)
	expect()
	if strings.Join(a.Keys(), ",") != "id,name,displayName,type,base30,base16,basedOn,createdAt,updatedAt" || a.Val("basedOn") != nil {
		t.Fatalf("created = %s", jsonx.Marshal(a))
	}
	if got := jsonx.MarshalString(a.Val("base30")); got != `{"1":"a","white":"#fff"}` {
		t.Fatalf("base30 = %s", got)
	}
	id := a.Val("id").(string)
	routetest.Want(t, reg, "POST", "/api/custom-themes", `{"name":"x","displayName":"Y","type":"light","base30":{},"base16":{}}`, 400)
	routetest.Want(t, reg, "PUT", "/api/custom-themes/"+id, `{"type":"sepia"}`, 400)
	u := routetest.Obj(t, reg, "PUT", "/api/custom-themes/"+id, `{"displayName":"Z","basedOn":"onedark"}`, 200)
	expect()
	if u.Val("displayName") != "Z" || u.Val("basedOn") != "onedark" {
		t.Fatalf("updated = %s", jsonx.Marshal(u))
	}
	routetest.Want(t, reg, "PUT", "/api/custom-themes/nope", `{"displayName":"Z"}`, 404)
	if l := routetest.Want(t, reg, "GET", "/api/custom-themes", "", 200).([]any); len(l) != 1 {
		t.Fatalf("list = %v", l)
	}
	// A falsy type passes Node's check and fails the CHECK constraint:
	// Node's 500 text is better-sqlite3's, so Go defers (nothing written).
	if _, err := routetest.Do(t, reg, "PUT", "/api/custom-themes/"+id, `{"type":""}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("CHECK failure: %v", err)
	}
	// id, createdAt and updatedAt in the body are ignored.
	created := routetest.Obj(t, reg, "GET", "/api/custom-themes/"+id, "", 200).Val("createdAt")
	pu := routetest.Obj(t, reg, "PUT", "/api/custom-themes/"+id, `{"id":"y","createdAt":"2000-01-01T00:00:00.000Z","updatedAt":"2000-01-01T00:00:00.000Z","displayName":"W"}`, 200)
	expect()
	if pu.Val("id") != id || pu.Val("createdAt") != created || pu.Val("updatedAt") == "2000-01-01T00:00:00.000Z" || pu.Val("displayName") != "W" {
		t.Fatalf("PUT with id/timestamps = %s", jsonx.Marshal(pu))
	}
	for _, body := range []string{`{"base30":"x"}`, `{"name":5}`} {
		if _, err := routetest.Do(t, reg, "PUT", "/api/custom-themes/"+id, body); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: %v, want defer", body, err)
		}
	}
	routetest.Want(t, reg, "DELETE", "/api/custom-themes/"+id, "", 204)
	expect()
	routetest.Want(t, reg, "DELETE", "/api/custom-themes/"+id, "", 404)
	routetest.Want(t, reg, "GET", "/api/custom-themes/"+id, "", 404)
}

func TestCustomThemesWritesDeferWithoutSettingsChannel(t *testing.T) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	Register(reg, func() *sql.DB { return db }, nil)
	routetest.Want(t, reg, "GET", "/api/custom-themes", "", 200)
	for _, c := range [][3]string{
		{"POST", "/api/custom-themes", `{"name":"a","displayName":"A","type":"dark","base30":{},"base16":{}}`},
		{"PUT", "/api/custom-themes/x", `{"displayName":"B"}`},
		{"DELETE", "/api/custom-themes/x", ""},
	} {
		if _, err := routetest.Do(t, reg, c[0], c[1], c[2]); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s %s: %v, want defer", c[0], c[1], err)
		}
	}
	var n int
	db.QueryRow(`SELECT count(*) FROM custom_themes`).Scan(&n)
	if n != 0 {
		t.Fatalf("a deferred write wrote %d rows", n)
	}
}
