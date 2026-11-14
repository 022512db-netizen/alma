package customthemes

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `CREATE TABLE custom_themes (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, display_name TEXT NOT NULL, type TEXT NOT NULL CHECK(type IN ('dark', 'light')), base_30 TEXT NOT NULL, base_16 TEXT NOT NULL, based_on TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`

func TestCustomThemesFlow(t *testing.T) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	Register(reg, func() *sql.DB { return db })

	routetest.Want(t, reg, "POST", "/api/custom-themes", `{"name":"x"}`, 400)
	if e := routetest.Obj(t, reg, "POST", "/api/custom-themes", `{"name":"x","displayName":"X","type":"blue","base30":{},"base16":{}}`, 400); e.Val("error") != `type must be "dark" or "light"` {
		t.Fatalf("error = %v", e.Val("error"))
	}
	a := routetest.Obj(t, reg, "POST", "/api/custom-themes", `{"name":"x","displayName":"X","type":"dark","base30":{"white":"#fff","1":"a"},"base16":{"base00":"#000"}}`, 201)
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
	if pu.Val("id") != id || pu.Val("createdAt") != created || pu.Val("updatedAt") == "2000-01-01T00:00:00.000Z" || pu.Val("displayName") != "W" {
		t.Fatalf("PUT with id/timestamps = %s", jsonx.Marshal(pu))
	}
	for _, body := range []string{`{"base30":"x"}`, `{"name":5}`} {
		if _, err := routetest.Do(t, reg, "PUT", "/api/custom-themes/"+id, body); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: %v, want defer", body, err)
		}
	}
	routetest.Want(t, reg, "DELETE", "/api/custom-themes/"+id, "", 204)
	routetest.Want(t, reg, "DELETE", "/api/custom-themes/"+id, "", 404)
	routetest.Want(t, reg, "GET", "/api/custom-themes/"+id, "", 404)
}
