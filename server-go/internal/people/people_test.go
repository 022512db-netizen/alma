package people

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestFrontmatterRoundTrip(t *testing.T) {
	fm, body := ParseFrontmatter("---\nname: \"Ann\"\nrole: 'dev'\n__proto__: x\nbad line\nurl: a:b\n---\n\nHello")
	if got := jsonx.MarshalString(fm); got != `{"name":"Ann","role":"dev","url":"a:b"}` {
		t.Fatalf("fm = %s", got)
	}
	if body != "Hello" {
		t.Fatalf("body = %q", body)
	}
	if fm, body := ParseFrontmatter("no frontmatter"); fm.Len() != 0 || body != "no frontmatter" {
		t.Fatal("plain text changed")
	}
	in, _ := jsonx.Parse([]byte(`{"a":"x","b":"","c":0,"d":2.5,"e":true,"f":false}`))
	s, ok := BuildFrontmatter(in.(*jsonx.Object))
	if !ok || s != "---\na: \"x\"\nd: \"2.5\"\ne: \"true\"\n---\n" {
		t.Fatalf("built = %q %v", s, ok)
	}
	if s, ok := BuildFrontmatter(jsonx.NewObject()); !ok || s != "" {
		t.Fatalf("empty = %q", s)
	}
	obj, _ := jsonx.Parse([]byte(`{"a":{}}`))
	if _, ok := BuildFrontmatter(obj.(*jsonx.Object)); ok {
		t.Fatal("an object value was stringified")
	}
}

func TestDecodeBase64(t *testing.T) {
	for in, want := range map[string]string{"aGk=": "hi", "aGk": "hi", "": ""} {
		if b, ok := DecodeBase64(in); !ok || string(b) != want {
			t.Errorf("%q = %q %v", in, b, ok)
		}
	}
	for _, in := range []string{"a", "aGk-", "aG=k", "aGk===", "a b="} {
		if _, ok := DecodeBase64(in); ok {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestPeopleRoutes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "people")
	reg := router.New("")
	(&Service{Dir: func() (string, error) { return dir, nil }}).Register(reg)

	if l := routetest.Want(t, reg, "GET", "/api/people", "", 200).([]any); len(l) != 0 {
		t.Fatalf("missing dir = %v", l)
	}
	p := routetest.Obj(t, reg, "PUT", "/api/people/bob", `{"content":"Hi","frontmatter":{"name":"Bob"}}`, 200)
	if jsonx.MarshalString(p) != `{"name":"bob","content":"Hi","frontmatter":{"name":"Bob"},"hasAvatar":false}` {
		t.Fatalf("put = %s", jsonx.Marshal(p))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "bob.md")); string(b) != "---\nname: \"Bob\"\n---\nHi" {
		t.Fatalf("file = %q", b)
	}
	routetest.Obj(t, reg, "PUT", "/api/people/alice", `{}`, 200)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)

	routetest.Want(t, reg, "POST", "/api/people/bob/avatar", `{"data":"data:image/png;base64,aGk="}`, 200)
	if b, _ := os.ReadFile(filepath.Join(dir, "bob.avatar.jpg")); string(b) != "hi" {
		t.Fatalf("avatar = %q", b)
	}
	w, err := routetest.Do(t, reg, "GET", "/api/people/bob/avatar", "")
	if err != nil || w.Code != 200 || w.Body.String() != "hi" || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("avatar GET = %v %d %q %q", err, w.Code, w.Body, w.Header().Get("Content-Type"))
	}
	l := routetest.Want(t, reg, "GET", "/api/people", "", 200).([]any)
	if len(l) != 2 || l[0].(*jsonx.Object).Val("name") != "alice" || l[1].(*jsonx.Object).Val("hasAvatar") != true {
		t.Fatalf("list = %s", jsonx.Marshal(l))
	}

	// A name that is not one path segment (an encoded %2F, a backslash,
	// "..") is a 400 on every route and never leaves the folder.
	os.WriteFile(filepath.Join(filepath.Dir(dir), "secret.md"), []byte("x"), 0o644)
	for _, name := range []string{"..%2Fsecret", "..%5Csecret", "%2E%2E", "."} {
		for _, rt := range [][3]string{
			{"GET", "", ""}, {"PUT", "", `{"content":"y"}`}, {"DELETE", "", ""},
			{"GET", "/avatar", ""}, {"POST", "/avatar", `{"data":"eA=="}`}, {"DELETE", "/avatar", ""},
		} {
			routetest.Want(t, reg, rt[0], "/api/people/"+name+rt[1], rt[2], 400)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(dir), "secret.md")); string(b) != "x" {
		t.Fatal("traversal touched a file outside the folder")
	}
	if _, err := routetest.Do(t, reg, "GET", "/api/people/%FF", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("bad escape: %v", err)
	}

	routetest.Want(t, reg, "DELETE", "/api/people/bob/avatar", "", 200)
	routetest.Want(t, reg, "GET", "/api/people/bob/avatar", "", 404)
	routetest.Want(t, reg, "DELETE", "/api/people/bob", "", 200)
	routetest.Want(t, reg, "GET", "/api/people/bob", "", 404)

	// A directory where a file should be is Node's EISDIR 500: deferred.
	os.Mkdir(filepath.Join(dir, "carl.md"), 0o755)
	if _, err := routetest.Do(t, reg, "GET", "/api/people/carl", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("dir entry: %v", err)
	}
}
