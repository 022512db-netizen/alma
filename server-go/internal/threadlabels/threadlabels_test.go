package threadlabels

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

const schema = `CREATE TABLE thread_labels (id TEXT PRIMARY KEY, name TEXT NOT NULL, color TEXT NOT NULL, sort_order INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`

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

func TestThreadLabelsBroadcastEveryWrite(t *testing.T) {
	db := routetest.DB(t, schema)
	ch := &wshub.Channel{Name: "settings"}
	reg := router.New("")
	Register(reg, func() *sql.DB { return db }, ch)
	c := dial(t, ch)
	expect := func() {
		t.Helper()
		m := next(t, c)
		if strings.Join(m.Keys(), ",") != "type,data,timestamp" || m.Val("type") != "labels_updated" || m.Val("data") != nil {
			t.Fatalf("broadcast = %s", jsonx.Marshal(m))
		}
	}

	if e := routetest.Obj(t, reg, "POST", "/api/thread-labels", `{"name":"x"}`, 400); e.Val("error") != "Missing required fields: name and color" {
		t.Fatalf("error = %v", e.Val("error"))
	}
	a := routetest.Obj(t, reg, "POST", "/api/thread-labels", `{"name":"Work","color":"#f00"}`, 201)
	expect()
	if strings.Join(a.Keys(), ",") != "id,name,color,sortOrder,createdAt,updatedAt" || a.Val("sortOrder") != 0.0 {
		t.Fatalf("created = %s", jsonx.Marshal(a))
	}
	id := a.Val("id").(string)
	routetest.Obj(t, reg, "POST", "/api/thread-labels", `{"name":"Home","color":"#0f0"}`, 201)
	expect()
	u := routetest.Obj(t, reg, "PUT", "/api/thread-labels/"+id, `{"color":"#00f"}`, 200)
	expect()
	if u.Val("color") != "#00f" || u.Val("name") != "Work" {
		t.Fatalf("updated = %s", jsonx.Marshal(u))
	}
	routetest.Want(t, reg, "PUT", "/api/thread-labels/nope", `{"color":"#00f"}`, 404)
	routetest.Want(t, reg, "PUT", "/api/thread-labels/reorder", `{"orderedIds":["x"]}`, 200)
	expect()
	list := routetest.Want(t, reg, "GET", "/api/thread-labels", "", 200).([]any)
	if len(list) != 2 {
		t.Fatalf("list = %s", jsonx.Marshal(list))
	}
	routetest.Want(t, reg, "DELETE", "/api/thread-labels/"+id, "", 204)
	expect()
	routetest.Want(t, reg, "DELETE", "/api/thread-labels/"+id, "", 404)
	routetest.Want(t, reg, "GET", "/api/thread-labels/"+id, "", 404)
}

func TestThreadLabelsWritesDeferWithoutSettingsChannel(t *testing.T) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	Register(reg, func() *sql.DB { return db }, nil)
	routetest.Want(t, reg, "GET", "/api/thread-labels", "", 200)
	for _, c := range [][3]string{
		{"POST", "/api/thread-labels", `{"name":"a","color":"b"}`},
		{"PUT", "/api/thread-labels/x", `{"name":"a"}`},
		{"PUT", "/api/thread-labels/reorder", `{"orderedIds":[]}`},
		{"DELETE", "/api/thread-labels/x", ""},
	} {
		if _, err := routetest.Do(t, reg, c[0], c[1], c[2]); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s %s: %v, want defer", c[0], c[1], err)
		}
	}
	var n int
	db.QueryRow(`SELECT count(*) FROM thread_labels`).Scan(&n)
	if n != 0 {
		t.Fatalf("a deferred write wrote %d rows", n)
	}
}
