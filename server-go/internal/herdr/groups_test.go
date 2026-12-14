package herdr

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func groupsReg(t *testing.T, dataDir string, err error) (*router.Registry, *[]map[string]ThreadGroup) {
	t.Helper()
	var got []map[string]ThreadGroup
	reg := router.New("")
	(&Service{DataDir: dataDir, GroupsChanged: func(_ context.Context, m map[string]ThreadGroup) error {
		got = append(got, m)
		return err
	}}).Register(reg)
	return reg, &got
}

func TestGroupsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	reg, got := groupsReg(t, dir, nil)
	put := func(body string) string {
		t.Helper()
		return jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/groups", body, 200))
	}
	if s := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/herdr/groups", "", 200)); s != `{"groups":{}}` {
		t.Fatal(s)
	}
	if s := put(`{"tab":"t1","group":{"id":"g1","name":"Mu 编辑与文档组件"}}`); s != `{"groups":{"t1":{"id":"g1","name":"Mu 编辑与文档组件"}}}` {
		t.Fatal(s)
	}
	if s := put(`{"tabs":["t2","t3"],"group":{"id":"g1","name":"Mu 编辑与文档组件"}}`); s != `{"groups":{"t1":{"id":"g1","name":"Mu 编辑与文档组件"},"t2":{"id":"g1","name":"Mu 编辑与文档组件"},"t3":{"id":"g1","name":"Mu 编辑与文档组件"}}}` {
		t.Fatal(s)
	}
	// Rename propagates to every member sharing id g1.
	if s := put(`{"rename":{"id":"g1","name":"Mu Docs"}}`); s != `{"groups":{"t1":{"id":"g1","name":"Mu Docs"},"t2":{"id":"g1","name":"Mu Docs"},"t3":{"id":"g1","name":"Mu Docs"}}}` {
		t.Fatal(s)
	}
	// Ungroup one tab.
	if s := put(`{"tab":"t2","group":null}`); s != `{"groups":{"t1":{"id":"g1","name":"Mu Docs"},"t3":{"id":"g1","name":"Mu Docs"}}}` {
		t.Fatal(s)
	}
	// Dissolve removes all remaining members of g1.
	if s := put(`{"tab":"t4","group":{"id":"g2","name":"Other"}}`); s != `{"groups":{"t1":{"id":"g1","name":"Mu Docs"},"t3":{"id":"g1","name":"Mu Docs"},"t4":{"id":"g2","name":"Other"}}}` {
		t.Fatal(s)
	}
	if s := put(`{"dissolve":"g1"}`); s != `{"groups":{"t4":{"id":"g2","name":"Other"}}}` {
		t.Fatal(s)
	}
	b, err := os.ReadFile(filepath.Join(dir, "herdr", "thread-groups.json"))
	if err != nil || string(b) != `{"t4":{"id":"g2","name":"Other"}}` {
		t.Fatalf("file %q %v", b, err)
	}
	if len(*got) != 6 || !reflect.DeepEqual((*got)[5], map[string]ThreadGroup{"t4": {ID: "g2", Name: "Other"}}) {
		t.Fatalf("pushed %+v", *got)
	}
	// A fresh service reads the persisted file.
	reg2, _ := groupsReg(t, dir, nil)
	if s := jsonx.MarshalString(routetest.Obj(t, reg2, "GET", "/api/herdr/groups", "", 200)); s != `{"groups":{"t4":{"id":"g2","name":"Other"}}}` {
		t.Fatal(s)
	}
}

func TestGroupsReplaceAndValidation(t *testing.T) {
	reg, _ := groupsReg(t, t.TempDir(), nil)
	// Control chars cleaned, bad entries dropped on replace.
	got := jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/groups",
		`{"groups":{"t1":{"id":"g_1","name":"  hello\nworld  "},"t2":{"id":"bad id!","name":"nope"},"t3":{"id":"g2","name":"   "}}}`, 200))
	if got != `{"groups":{"t1":{"id":"g_1","name":"hello world"}}}` {
		t.Fatal(got)
	}
	for _, body := range []string{
		`{}`,
		`{"tab":"t1"}`,
		`{"tab":"t1","group":{"id":"bad space","name":"ok"}}`,
		`{"tab":"t1","group":{"id":"g1","name":"   "}}`,
		`{"tabs":[],"group":null}`,
		`{"rename":{"id":"g1","name":""}}`,
		`{"dissolve":""}`,
		`{"groups":[]}`,
	} {
		routetest.Obj(t, reg, "PUT", "/api/herdr/groups", body, 400)
	}
	for _, body := range []string{"[1]", "{bad", `{"tab":"\udc00","group":null}`} {
		if _, err := routetest.Do(t, reg, "PUT", "/api/herdr/groups", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: %v, want defer", body, err)
		}
	}
}

func TestGroupsNotRegisteredWithoutHook(t *testing.T) {
	reg := router.New("")
	(&Service{DataDir: t.TempDir()}).Register(reg)
	if reg.Lookup(httptest.NewRequest("GET", "/api/herdr/groups", nil)) != nil {
		t.Fatal("groups served without hook")
	}
}
