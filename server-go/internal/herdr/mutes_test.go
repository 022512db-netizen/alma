package herdr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type pushed struct{ workspaces, tabs []string }

func mutesReg(t *testing.T, dataDir string, err error) (*router.Registry, *[]pushed) {
	t.Helper()
	var got []pushed
	reg := router.New("")
	(&Service{DataDir: dataDir, MutesChanged: func(_ context.Context, ws, tabs []string) error {
		got = append(got, pushed{ws, tabs})
		return err
	}}).Register(reg)
	return reg, &got
}

func TestMutesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	reg, got := mutesReg(t, dir, nil)
	if s := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/herdr/mutes", "", 200)); s != `{"workspaces":[],"tabs":[]}` {
		t.Fatal(s)
	}
	routetest.Obj(t, reg, "PUT", "/api/herdr/mutes", `{"workspace":"w2"}`, 200)
	routetest.Obj(t, reg, "PUT", "/api/herdr/mutes", `{"workspace":"w1","muted":true}`, 200)
	// A tab wins over a workspace in the same body.
	s := jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/mutes", `{"workspace":"w3","tab":"t1"}`, 200))
	if s != `{"workspaces":["w1","w2"],"tabs":["t1"]}` {
		t.Fatal(s)
	}
	// Only false unmutes.
	routetest.Obj(t, reg, "PUT", "/api/herdr/mutes", `{"workspace":"w2","muted":0}`, 200)
	s = jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/mutes", `{"workspace":"w2","muted":false}`, 200))
	if s != `{"workspaces":["w1"],"tabs":["t1"]}` {
		t.Fatal(s)
	}
	b, err := os.ReadFile(filepath.Join(dir, "herdr", "muted-workspaces.json"))
	if err != nil || string(b) != s {
		t.Fatalf("file %q %v", b, err)
	}
	last := (*got)[len(*got)-1]
	if len(*got) != 5 || !reflect.DeepEqual(last, pushed{[]string{"w1"}, []string{"t1"}}) {
		t.Fatalf("pushed %+v", *got)
	}
	// A fresh service reads the file.
	reg2, _ := mutesReg(t, dir, nil)
	if s2 := jsonx.MarshalString(routetest.Obj(t, reg2, "GET", "/api/herdr/mutes", "", 200)); s2 != s {
		t.Fatal(s2)
	}
}

func TestMutesBadRequests(t *testing.T) {
	reg, got := mutesReg(t, t.TempDir(), nil)
	for _, body := range []string{"", "{}", `{"workspace":""}`, `{"tab":3}`, `{"muted":true}`} {
		s := jsonx.MarshalString(routetest.Obj(t, reg, "PUT", "/api/herdr/mutes", body, 400))
		if s != `{"error":{"code":"bad_request","message":"workspace or tab is required"}}` {
			t.Fatalf("%q: %s", body, s)
		}
	}
	for _, body := range []string{"[1]", "{bad", `{"tab":"\udc00"}`, "{\"tab\":\"a\xff\"}"} {
		if _, err := routetest.Do(t, reg, "PUT", "/api/herdr/mutes", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: %v, want defer", body, err)
		}
	}
	if len(*got) != 0 {
		t.Fatalf("pushed %+v", *got)
	}
}

func TestMutesFiles(t *testing.T) {
	write := func(t *testing.T, body string) string {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "herdr"), 0o755)
		if err := os.WriteFile(filepath.Join(dir, "herdr", "muted-workspaces.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	for body, want := range map[string]string{
		`["w2",1,"w1"]`:                       `{"workspaces":["w1","w2"],"tabs":[]}`,
		`{"workspaces":"x","tabs":["b","a"]}`: `{"workspaces":[],"tabs":["a","b"]}`,
		`{not json`:                           `{"workspaces":[],"tabs":[]}`,
		`null`:                                `{"workspaces":[],"tabs":[]}`,
		`["～","😀"]`:                           `{"workspaces":["😀","～"],"tabs":[]}`,
	} {
		reg, _ := mutesReg(t, write(t, body), nil)
		if s := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/herdr/mutes", "", 200)); s != want {
			t.Errorf("%s: %s", body, s)
		}
	}
	reg, _ := mutesReg(t, write(t, `["\ud800"]`), nil)
	if _, err := routetest.Do(t, reg, "GET", "/api/herdr/mutes", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("lone surrogate: %v", err)
	}
}

func TestMutesUnwritableAndNodeDown(t *testing.T) {
	dir := t.TempDir()
	// herdr is a file, so the folder can't be made: the choice lasts this run.
	if err := os.WriteFile(filepath.Join(dir, "herdr"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	reg, got := mutesReg(t, dir, errors.New("node down"))
	routetest.Obj(t, reg, "PUT", "/api/herdr/mutes", `{"tab":"t1"}`, 200)
	if s := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/herdr/mutes", "", 200)); s != `{"workspaces":[],"tabs":["t1"]}` {
		t.Fatal(s)
	}
	if len(*got) != 1 {
		t.Fatalf("pushed %+v", *got)
	}
}
