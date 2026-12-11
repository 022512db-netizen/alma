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
		t.Skip("POSIX paths (Windows: g311_test.go)")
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

	l, derr := listFolders("", false, home)
	if derr != nil {
		t.Fatalf("home: %v", derr)
	}
	if l.path != home || l.home != home || l.parent != filepath.Dir(home) || !reflect.DeepEqual(l.dirs, []string{"A", "a9", "a10", "b", "link", "proj"}) {
		t.Fatalf("home: %+v", l)
	}
	if l, _ := listFolders(" ~ ", true, home); !reflect.DeepEqual(l.dirs, []string{".hidden", "A", "a9", "a10", "b", "link", "proj"}) {
		t.Fatalf("hidden: %v", l.dirs)
	}
	if l, _ := listFolders("~/proj/", false, home); l.path != filepath.Join(home, "proj") || !reflect.DeepEqual(l.dirs, []string{"src"}) {
		t.Fatalf("~/proj: %+v", l)
	}
	if l, _ := listFolders(home+"/proj/src/..", false, home); l.path != filepath.Join(home, "proj") {
		t.Fatalf("resolve: %+v", l)
	}
	if l, _ := listFolders("/", false, home); l.path != "/" || l.parent != "" || jsonx.MarshalString(l.object().Val("parent")) != "null" {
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
		_, derr := listFolders(c.dir, false, home)
		if derr == nil || derr.status != c.status || derr.msg != c.msg {
			t.Errorf("%q: %+v", c.dir, derr)
		}
	}
	// G311: a name outside printable ASCII is sorted in Go too (Node
	// mounts no herdr route to leave it to).
	os.Mkdir(filepath.Join(home, "é"), 0o755)
	os.Mkdir(filepath.Join(home, "中文"), 0o755)
	if l, derr := listFolders("", false, home); derr != nil || !reflect.DeepEqual(l.dirs, []string{"A", "a9", "a10", "b", "é", "link", "proj", "中文"}) {
		t.Fatalf("non-ASCII: %v %v", l, derr)
	}
}

func TestMakeFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX paths (Windows: g311_test.go)")
	}
	home := t.TempDir()
	p, derr := makeFolder("~", "  new  ", home)
	if derr != nil || p != filepath.Join(home, "new") {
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
		_, derr := makeFolder(c.dir, c.name, home)
		if derr == nil || derr.status != c.status || derr.msg != c.msg {
			t.Errorf("%q %q: %+v", c.dir, c.name, derr)
		}
	}
}

func TestDirsRoutes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX paths (Windows: g311_test.go)")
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
	// G311: what was once left to Node is Go's, as String() reads it: a
	// repeated key is an array joined with commas, never === 'true'.
	for _, c := range []struct {
		method, target string
		body           []byte
		code           int
		want           string
	}{
		{"GET", "/api/herdr/dirs?path=a&path=b", nil, 400, `{"error":"absolute path required"}`},
		{"GET", "/api/herdr/dirs?path=~&hidden=true&hidden=true", nil, 200, `{"path":"` + home + `","parent":"` + filepath.Dir(home) + `","home":"` + home + `","dirs":["made"]}`},
		{"POST", "/api/herdr/dirs", []byte(`{"path":["` + home + `"],"name":"x"}`), 200, `{"path":"` + home + `/x"}`},
		{"POST", "/api/herdr/dirs", []byte(`{"name":5}`), 200, `{"path":"` + home + `/5"}`},
	} {
		if code, b, err := call(c.method, c.target, c.body); err != nil || code != c.code || b != c.want {
			t.Errorf("%s %s %s: %d %s %v", c.method, c.target, c.body, code, b, err)
		}
	}
}
