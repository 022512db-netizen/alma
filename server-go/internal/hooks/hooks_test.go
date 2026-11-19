package hooks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type fakeBridge struct {
	ops    []string
	config any
	err    error
}

func (f *fakeBridge) call(_ context.Context, op string, config any) (*nodebridge.Answer, error) {
	f.ops = append(f.ops, op)
	f.config = config
	if f.err != nil {
		return nil, f.err
	}
	return &nodebridge.Answer{Status: 200, Body: `{"op":"` + op + `"}`}, nil
}

func setup(t *testing.T) (*router.Registry, *fakeBridge, string) {
	dir := t.TempDir()
	p := filepath.Join(dir, "cfg", "alma", "hooks.json")
	f := &fakeBridge{}
	reg := router.New("")
	Register(reg, &Service{Bridge: f.call, Path: func() (string, bool) { return p, true }})
	return reg, f, p
}

func TestGetReloadPath(t *testing.T) {
	reg, f, p := setup(t)
	t.Setenv(GetEnv, "1") // GET as hooksManager answers it
	w, err := routetest.Do(t, reg, "GET", "/api/hooks", "")
	if err != nil || w.Code != 200 || w.Body.String() != `{"op":"get"}` {
		t.Fatalf("get: %v %d %s", err, w.Code, w.Body)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	w, err = routetest.Do(t, reg, "POST", "/api/hooks/reload", "")
	if err != nil || w.Body.String() != `{"op":"reload"}` {
		t.Fatalf("reload: %v %s", err, w.Body)
	}
	if got := routetest.Obj(t, reg, "GET", "/api/hooks/path", "", 200).Val("path"); got != p {
		t.Fatalf("path %v", got)
	}
	if len(f.ops) != 2 {
		t.Fatalf("ops %v", f.ops)
	}
	f.err = errors.New("down")
	if _, err := routetest.Do(t, reg, "GET", "/api/hooks", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("bridge down: %v", err)
	}
}

func TestPut(t *testing.T) {
	reg, f, p := setup(t)
	for _, body := range []string{"", "{}", `{"config":null}`, `{"config":[1]}`, `{"config":"x"}`, `{"config":0}`} {
		got := routetest.Obj(t, reg, "PUT", "/api/hooks", body, 400)
		if s := string(jsonx.Marshal(got)); s != `{"error":"config (object) is required"}` {
			t.Fatalf("%q: %s", body, s)
		}
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("validation wrote the file: %v", err)
	}
	for _, body := range []string{"[1]", "{bad", `{"config":{"a":"\ud800"}}`} {
		if _, err := routetest.Do(t, reg, "PUT", "/api/hooks", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: %v, want defer", body, err)
		}
	}
	w, err := routetest.Do(t, reg, "PUT", "/api/hooks", `{"config":{"hooks":{"b":[{"command":"echo"}],"a":{}},"1":true}}`)
	if err != nil || w.Code != 200 || w.Body.String() != `{"op":"apply"}` {
		t.Fatalf("put: %v %d %s", err, w.Code, w.Body)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"1\": true,\n  \"hooks\": {\n    \"b\": [\n      {\n        \"command\": \"echo\"\n      }\n    ],\n    \"a\": {}\n  }\n}"
	if string(data) != want {
		t.Fatalf("file %q", data)
	}
	if s := jsonx.MarshalString(f.config); s != `{"1":true,"hooks":{"b":[{"command":"echo"}],"a":{}}}` {
		t.Fatalf("applied %s", s)
	}
}

func TestPutWriteFailureDefers(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeBridge{}
	reg := router.New("")
	Register(reg, &Service{Bridge: f.call, Path: func() (string, bool) { return filepath.Join(blocker, "hooks.json"), true }})
	if _, err := routetest.Do(t, reg, "PUT", "/api/hooks", `{"config":{}}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("%v, want defer", err)
	}
	if len(f.ops) != 0 {
		t.Fatalf("applied after a failed write: %v", f.ops)
	}
}

// GET /api/hooks reads hooks.json as loadConfig does.
func TestGetFromFile(t *testing.T) {
	reg, f, p := setup(t)
	get := func() string {
		t.Helper()
		w, err := routetest.Do(t, reg, "GET", "/api/hooks", "")
		if err != nil {
			return "defer"
		}
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Fatalf("%d %q", w.Code, w.Header().Get("Content-Type"))
		}
		return w.Body.String()
	}
	pj := jsonx.Marshal(p)
	wrap := func(config string) string { return `{"config":` + config + `,"configPath":` + string(pj) + `}` }
	write := func(s string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(s), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	// No file: { hooks: {} }.
	if got := get(); got != wrap(`{"hooks":{}}`) {
		t.Fatalf("no file: %s", got)
	}
	// JSON.parse then JSON.stringify: key order, duplicate keys (the last
	// value at the first position), number forms.
	write("{\n \"x\": 1.50, \"hooks\": {\"tool.willExecute\": [{\"matcher\": \"a\", \"hooks\": [{\"type\": \"command\", \"command\": \"echo\", \"timeout\": 1e3}]}]}, \"x\": 2\n}")
	if got := get(); got != wrap(`{"x":2,"hooks":{"tool.willExecute":[{"matcher":"a","hooks":[{"type":"command","command":"echo","timeout":1000}]}]}}`) {
		t.Fatalf("object: %s", got)
	}
	// A falsy hooks is replaced in place; a missing one is appended.
	write(`{"hooks": null, "a": 1}`)
	if got := get(); got != wrap(`{"hooks":{},"a":1}`) {
		t.Fatalf("null hooks: %s", got)
	}
	write(`{"a": 1}`)
	if got := get(); got != wrap(`{"a":1,"hooks":{}}`) {
		t.Fatalf("no hooks: %s", got)
	}
	if len(f.ops) != 0 {
		t.Fatalf("asked Node: %v", f.ops)
	}
	// What loadConfig reads differently goes to Node.
	for _, body := range []string{`{"hooks":`, `[1]`, `null`, `"s"`, "{\"a\":\"\\ud800\"}", "{\"a\":\"\xff\"}", "\ufeff{}"} {
		write(body)
		if got := get(); got != `{"op":"get"}` {
			t.Fatalf("%q: %s", body, got)
		}
	}
	os.Remove(p)
	os.Mkdir(p, 0o777) // a read error
	if got := get(); got != `{"op":"get"}` {
		t.Fatalf("read error: %s", got)
	}
	if len(f.ops) != 8 {
		t.Fatalf("ops %v", f.ops)
	}
}
