package herdr

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The cases of electron/herdr/files.test.ts for listFolders and makeFolder.

func TestListFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("left to Node")
	}
	home := t.TempDir()
	for _, d := range []string{"b", "A", "a10", "a9", ".hidden", "proj/src"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(home, "file.txt"), []byte("x"), 0o644)
	os.Symlink(filepath.Join(home, "proj"), filepath.Join(home, "link"))
	os.Symlink(filepath.Join(home, "nowhere"), filepath.Join(home, "dangling"))

	l, derr, ok := listFolders("", false, home)
	if !ok || derr != nil {
		t.Fatalf("home: %v %v", derr, ok)
	}
	if l.path != home || l.home != home || l.parent != filepath.Dir(home) || !reflect.DeepEqual(l.dirs, []string{"A", "a9", "a10", "b", "link", "proj"}) {
		t.Fatalf("home: %+v", l)
	}
	if l, _, _ := listFolders(" ~ ", true, home); !reflect.DeepEqual(l.dirs, []string{".hidden", "A", "a9", "a10", "b", "link", "proj"}) {
		t.Fatalf("hidden: %v", l.dirs)
	}
	if l, _, _ := listFolders("~/proj/", false, home); l.path != filepath.Join(home, "proj") || !reflect.DeepEqual(l.dirs, []string{"src"}) {
		t.Fatalf("~/proj: %+v", l)
	}
	if l, _, _ := listFolders(home+"/proj/src/..", false, home); l.path != filepath.Join(home, "proj") {
		t.Fatalf("resolve: %+v", l)
	}
	if l, _, _ := listFolders("/", false, home); l.path != "/" || l.parent != "" || jsonx.MarshalString(l.object().Val("parent")) != "null" {
		t.Fatalf("root: %+v", l)
	}
	for _, c := range []struct {
		dir    string
		status int
		msg    string
	}{
		{"relative", 400, "absolute path required"},
		{"~other", 400, "absolute path required"},
		{home + "/missing", 404, "ENOENT: no such file or directory, scandir '" + home + "/missing'"},
		{home + "/file.txt", 404, "ENOTDIR: not a directory, scandir '" + home + "/file.txt'"},
	} {
		_, derr, ok := listFolders(c.dir, false, home)
		if !ok || derr == nil || derr.status != c.status || derr.msg != c.msg {
			t.Errorf("%q: %+v %v", c.dir, derr, ok)
		}
	}
	os.Mkdir(filepath.Join(home, "é"), 0o755)
	if _, _, ok := listFolders("", false, home); ok {
		t.Fatal("non-ASCII name sorted in Go")
	}
}

func TestMakeFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("left to Node")
	}
	home := t.TempDir()
	p, derr, ok := makeFolder("~", "  new  ", home)
	if !ok || derr != nil || p != filepath.Join(home, "new") {
		t.Fatalf("make: %q %v", p, derr)
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		t.Fatalf("not made: %v", err)
	}
	for _, c := range []struct {
		dir, name string
		status    int
		msg       string
	}{
		{"", "new", 409, "EEXIST: file already exists, mkdir '" + home + "/new'"},
		{"", "", 400, "not a folder name"},
		{"", "..", 400, "not a folder name"},
		{"", "a/b", 400, "not a folder name"},
		{"", `a\b`, 400, "not a folder name"},
		{"rel", "x", 400, "absolute path required"},
		{home + "/missing", "x", 404, "ENOENT: no such file or directory, scandir '" + home + "/missing'"},
	} {
		_, derr, ok := makeFolder(c.dir, c.name, home)
		if !ok || derr == nil || derr.status != c.status || derr.msg != c.msg {
			t.Errorf("%q %q: %+v %v", c.dir, c.name, derr, ok)
		}
	}
}

func TestDirsRoutes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("left to Node")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := &Service{}
	call := func(method, target string, body []byte) (int, string, error) {
		r := httptest.NewRequest(method, target, bytes.NewReader(body))
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h := s.listDirs
		if method == http.MethodPost {
			h = s.makeDir
		}
		err := h(w, r, body, false)
		return w.Code, w.Body.String(), err
	}
	if code, b, err := call("POST", "/api/herdr/dirs", []byte(`{"path":"","name":"made"}`)); err != nil || code != 200 || b != `{"path":"`+home+`/made"}` {
		t.Fatalf("post: %d %s %v", code, b, err)
	}
	if code, b, err := call("GET", "/api/herdr/dirs", nil); err != nil || code != 200 || b != `{"path":"`+home+`","parent":"`+filepath.Dir(home)+`","home":"`+home+`","dirs":["made"]}` {
		t.Fatalf("get: %d %s %v", code, b, err)
	}
	if code, b, _ := call("GET", "/api/herdr/dirs?path=x", nil); code != 400 || b != `{"error":"absolute path required"}` {
		t.Fatalf("relative: %d %s", code, b)
	}
	if code, b, _ := call("POST", "/api/herdr/dirs", []byte(`{"name":"made"}`)); code != 409 || b != `{"error":"EEXIST: file already exists, mkdir '`+home+`/made'","code":"EEXIST"}` {
		t.Fatalf("exists: %d %s", code, b)
	}
	for _, c := range []struct {
		method, target string
		body           []byte
	}{
		{"GET", "/api/herdr/dirs?path=a&path=b", nil},
		{"POST", "/api/herdr/dirs", []byte(`{"path":["/"],"name":"x"}`)},
		{"POST", "/api/herdr/dirs", []byte(`{"name":5}`)},
	} {
		if _, _, err := call(c.method, c.target, c.body); err == nil {
			t.Errorf("%s %s %s served", c.method, c.target, c.body)
		}
	}
}
