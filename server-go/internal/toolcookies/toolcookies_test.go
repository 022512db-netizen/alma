package toolcookies

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func setup(t *testing.T) (*router.Registry, *Service, *int, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	calls := 0
	s := &Service{DataDir: dir, Invalidate: func(context.Context) error { calls++; return nil },
		Now: func() time.Time { return time.UnixMilli(2_000_000_000_000) }}
	reg := router.New("")
	s.Register(reg)
	return reg, s, &calls, filepath.Join(dir, FileName)
}

func do(t *testing.T, reg *router.Registry, method, target, body string) string {
	t.Helper()
	w, err := routetest.Do(t, reg, method, target, body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	return strconv.Itoa(w.Code) + " " + w.Body.String()
}

func isDefer(t *testing.T, reg *router.Registry, method, target, body string) {
	t.Helper()
	if _, err := routetest.Do(t, reg, method, target, body); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("%s %s %s: err = %v, want defer", method, target, body, err)
	}
}

func TestRoutes(t *testing.T) {
	reg, _, calls, file := setup(t)
	if got := do(t, reg, "GET", "/api/tool-cookies", ""); got != `200 {"success":true,"cookies":[]}` {
		t.Fatal(got)
	}
	for _, b := range []string{`{}`, `{"cookies":{}}`, `{"cookies":null}`} {
		if got := do(t, reg, "POST", "/api/tool-cookies", b); got != `400 {"success":false,"error":"Invalid cookie format: expected an array"}` {
			t.Fatal(b, got)
		}
	}
	if *calls != 0 {
		t.Fatal("a 400 wrote")
	}
	got := do(t, reg, "POST", "/api/tool-cookies", `{"cookies":[`+
		`{"name":"a","value":"1","domain":".Ex.com"},`+
		`{"name":"b","value":2,"domain":"www.ex.com","path":"/p","secure":1,"httpOnly":true,"sameSite":"lax","expirationDate":4102444800,"hostOnly":false},`+
		`{"name":"c","value":null,"domain":"ex.com","expirationDate":-1,"sameSite":"Lax","hostOnly":null},`+
		`{"name":"skip"},{"value":"x","domain":"d"},"junk",null,[1],`+
		`{"name":"a","value":"again","domain":"ex.com"}]}`)
	if got != `200 {"success":true,"importedCount":4}` {
		t.Fatal(got)
	}
	if *calls != 1 {
		t.Fatalf("invalidate calls %d", *calls)
	}
	// .Ex.com and ex.com share a key: the later one replaced the first in place.
	want := `[{"name":"a","value":"again","domain":"ex.com","path":"/","secure":false,"httpOnly":false,"hostOnly":true,"sameSite":"unspecified"},` +
		`{"name":"b","value":"2","domain":"www.ex.com","path":"/p","secure":true,"httpOnly":true,"hostOnly":false,"expirationDate":4102444800,"sameSite":"lax"},` +
		`{"name":"c","value":"null","domain":"ex.com","path":"/","secure":false,"httpOnly":false,"hostOnly":true,"sameSite":"unspecified"}]`
	b, err := os.ReadFile(file)
	if err != nil || string(b) != want {
		t.Fatalf("file %s %v\nwant %s", b, err, want)
	}
	if fi, _ := os.Stat(file); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	wantB := `{"name":"b","value":"2","domain":"www.ex.com","path":"/p","secure":true,"httpOnly":true,"hostOnly":false,"expirationDate":4102444800,"sameSite":"lax"}`
	if got := do(t, reg, "GET", "/api/tool-cookies?domain=www.EX.com", ""); got != `200 {"success":true,"cookies":[`+wantB+`]}` {
		t.Fatal(got)
	}
	if got := do(t, reg, "GET", "/api/tool-cookies?domain=", ""); got != `200 {"success":true,"cookies":`+want+`}` {
		t.Fatal(got)
	}

	// Node (a deferred request) rewrote the file: Go reads it again, keeping
	// the file's key order and dropping expired cookies at load.
	ext := `[{"z":1,"name":"n","domain":"ex.com","value":"v"},{"name":"old","value":"v","domain":"ex.com","expirationDate":1000}]`
	if err := os.WriteFile(file, []byte(ext), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	_ = os.Chtimes(file, future, future)
	if got := do(t, reg, "GET", "/api/tool-cookies", ""); got != `200 {"success":true,"cookies":[{"z":1,"name":"n","domain":"ex.com","value":"v"}]}` {
		t.Fatal(got)
	}
	if got := do(t, reg, "DELETE", "/api/tool-cookies?domain=other.com", ""); got != `200 {"success":true,"clearedCount":0}` {
		t.Fatal(got)
	}
	if b, _ := os.ReadFile(file); string(b) != `[{"z":1,"name":"n","domain":"ex.com","value":"v"}]` {
		t.Fatalf("file %s", b)
	}
	if got := do(t, reg, "DELETE", "/api/tool-cookies", ""); got != `200 {"success":true,"clearedCount":1}` {
		t.Fatal(got)
	}
	if b, _ := os.ReadFile(file); string(b) != `[]` {
		t.Fatalf("file %s", b)
	}
	if *calls != 3 {
		t.Fatalf("invalidate calls %d", *calls)
	}
	if ents, _ := os.ReadDir(filepath.Dir(file)); len(ents) != 1 {
		t.Fatalf("temp files left: %v", ents)
	}
}

func TestDefers(t *testing.T) {
	reg, _, calls, file := setup(t)
	for _, b := range []string{
		`[]`, `"x"`,
		`{"cookies":[{"name":{},"value":"1","domain":"d"}]}`,
		`{"cookies":[{"name":"a","value":[1],"domain":"d"}]}`,
		`{"cookies":[{"name":"a","value":"1","domain":"d","path":5}]}`,
		`{"cookies":[{"name":"a","value":"1","domain":"bücher.de"}]}`,
		`{"cookies":[{"name":"a","value":"\ud800","domain":"d"}]}`,
	} {
		isDefer(t, reg, "POST", "/api/tool-cookies", b)
	}
	for _, q := range []string{"?domain=a&domain=b", "?domain=b%C3%BC.de", "?a;b", "?domain=%zz"} {
		isDefer(t, reg, "GET", "/api/tool-cookies"+q, "")
		isDefer(t, reg, "DELETE", "/api/tool-cookies"+q, "")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`[null]`, `[1]`, `[{"name":"a","domain":"d","expirationDate":"5"}]`,
		`[{"name":1,"domain":"d"}]`, `[{"name":"a","domain":"bücher.de"}]`, `[{"name":"a"}]`,
		`[{"name":"a","domain":"d","path":true}]`, "[{\"name\":\"\xff\",\"domain\":\"d\"}]", `[{"name":"\udc00","domain":"d"}]`,
	} {
		if err := os.WriteFile(file, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		isDefer(t, reg, "GET", "/api/tool-cookies", "")
		isDefer(t, reg, "POST", "/api/tool-cookies", `{"cookies":[]}`)
		isDefer(t, reg, "DELETE", "/api/tool-cookies", "")
	}
	if *calls != 0 {
		t.Fatal("a deferred request wrote")
	}
	// Not JSON, or not an array: an empty jar, as in Node.
	_ = os.Remove(file)
	for _, s := range []string{`{`, `{"a":1}`} {
		if err := os.WriteFile(file, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := do(t, reg, "GET", "/api/tool-cookies", ""); got != `200 {"success":true,"cookies":[]}` {
			t.Fatal(s, got)
		}
	}
	// An existing file keeps its mode across the atomic rewrite.
	do(t, reg, "POST", "/api/tool-cookies", `{"cookies":[]}`)
	if fi, _ := os.Stat(file); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", fi.Mode())
	}
}
