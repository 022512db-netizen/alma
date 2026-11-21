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

func pinsReg(t *testing.T, dataDir string, err error) (*router.Registry, *[][]string) {
	t.Helper()
	var got [][]string
	reg := router.New("")
	(&Service{DataDir: dataDir, PinsChanged: func(_ context.Context, tabs []string) error {
		got = append(got, tabs)
		return err
	}}).Register(reg)
	return reg, &got
}

func TestPinsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	reg, got := pinsReg(t, dir, nil)
	put := func(body string) string {
		t.Helper()
		return jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/pins", body, 200))
	}
	if s := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/herdr/pins", "", 200)); s != `{"tabs":[]}` {
		t.Fatal(s)
	}
	put(`{"tab":"t2"}`)
	put(`{"tab":"t1","pinned":true}`)
	// Pinned again keeps its place; only false unpins.
	if s := put(`{"tab":"t2","pinned":0}`); s != `{"tabs":["t2","t1"]}` {
		t.Fatal(s)
	}
	put(`{"tab":"t3"}`)
	if s := put(`{"tab":"t2","pinned":false}`); s != `{"tabs":["t1","t3"]}` {
		t.Fatal(s)
	}
	if s := put(`{"tab":"gone","pinned":false}`); s != `{"tabs":["t1","t3"]}` {
		t.Fatal(s)
	}
	b, err := os.ReadFile(filepath.Join(dir, "herdr", "pinned-tabs.json"))
	if err != nil || string(b) != `["t1","t3"]` {
		t.Fatalf("file %q %v", b, err)
	}
	if len(*got) != 6 || !reflect.DeepEqual((*got)[5], []string{"t1", "t3"}) {
		t.Fatalf("pushed %q", *got)
	}
	// A fresh service reads the file.
	reg2, _ := pinsReg(t, dir, nil)
	if s := jsonx.MarshalString(routetest.Obj(t, reg2, "GET", "/api/herdr/pins", "", 200)); s != `{"tabs":["t1","t3"]}` {
		t.Fatal(s)
	}
}

func TestPinsReplace(t *testing.T) {
	reg, got := pinsReg(t, t.TempDir(), nil)
	routetest.Obj(t, reg, "PUT", "/api/herdr/pins", `{"tab":"t1"}`, 200)
	// Strings only, each once, none empty; a tab wins over tabs.
	if s := jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/pins", `{"tabs":["t3",1,"t1","","t3",null]}`, 200)); s != `{"tabs":["t3","t1"]}` {
		t.Fatal(s)
	}
	if s := jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/pins", `{"tab":"t4","tabs":[]}`, 200)); s != `{"tabs":["t3","t1","t4"]}` {
		t.Fatal(s)
	}
	if s := jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/pins", `{"tabs":[]}`, 200)); s != `{"tabs":[]}` {
		t.Fatal(s)
	}
	if len(*got) != 4 || len((*got)[3]) != 0 {
		t.Fatalf("pushed %q", *got)
	}
}

func TestPinsBadRequests(t *testing.T) {
	reg, got := pinsReg(t, t.TempDir(), nil)
	for _, body := range []string{"", "{}", `{"tab":""}`, `{"tab":3}`, `{"tabs":"t1"}`, `{"pinned":true}`} {
		s := jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/pins", body, 400))
		if s != `{"error":{"code":"bad_request","message":"tab or tabs is required"}}` {
			t.Fatalf("%q: %s", body, s)
		}
	}
	for _, body := range []string{"[1]", "{bad", `{"tab":"\udc00"}`, "{\"tab\":\"a\xff\"}"} {
		if _, err := routetest.Do(t, reg, "PUT", "/api/herdr/pins", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: %v, want defer", body, err)
		}
	}
	if len(*got) != 0 {
		t.Fatalf("pushed %q", *got)
	}
}

func TestPinsFiles(t *testing.T) {
	write := func(t *testing.T, body string) string {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "herdr"), 0o755)
		if err := os.WriteFile(filepath.Join(dir, "herdr", "pinned-tabs.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	for body, want := range map[string]string{
		`["t2",1,"t1","t2"]`: `{"tabs":["t2","t1"]}`,
		`{"tabs":["t1"]}`:    `{"tabs":[]}`,
		`{not json`:          `{"tabs":[]}`,
		`null`:               `{"tabs":[]}`,
	} {
		reg, _ := pinsReg(t, write(t, body), nil)
		if s := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/herdr/pins", "", 200)); s != want {
			t.Errorf("%s: %s", body, s)
		}
	}
	reg, _ := pinsReg(t, write(t, `["\ud800"]`), nil)
	if _, err := routetest.Do(t, reg, "GET", "/api/herdr/pins", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("lone surrogate: %v", err)
	}
}

func TestPinsUnwritableAndNodeDown(t *testing.T) {
	dir := t.TempDir()
	// herdr is a file, so the folder can't be made: the pins last this run.
	if err := os.WriteFile(filepath.Join(dir, "herdr"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	reg, got := pinsReg(t, dir, errors.New("node down"))
	routetest.Obj(t, reg, "PUT", "/api/herdr/pins", `{"tab":"t1"}`, 200)
	if s := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/herdr/pins", "", 200)); s != `{"tabs":["t1"]}` {
		t.Fatal(s)
	}
	if len(*got) != 1 {
		t.Fatalf("pushed %q", *got)
	}
}

func TestPinsNotRegisteredWithoutNode(t *testing.T) {
	reg := router.New("")
	(&Service{DataDir: t.TempDir()}).Register(reg)
	if reg.Lookup(httptest.NewRequest("GET", "/api/herdr/pins", nil)) != nil {
		t.Fatal("pins served without a way to tell Node")
	}
}
