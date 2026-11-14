//go:build contract

package contract

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// GET and POST /api/herdr/dirs: a folder's subfolders, and a new folder
// there (listFolders and makeFolder in electron/herdr/files.ts). Folders
// are made only under the server's sandbox HOME.

func TestCtHerdrDirs(t *testing.T) {
	c := newClient(t)
	home := ctSandboxHome(t, c)
	root := filepath.Join(home, uniq("ct-dirs"))
	for _, d := range []string{"b", "A", "a10", "a9", ".hidden", "proj/src"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644)
	os.Symlink(filepath.Join(root, "proj"), filepath.Join(root, "link"))
	os.Symlink(filepath.Join(root, "nowhere"), filepath.Join(root, "dangling"))
	q := func(p string, hidden bool) string {
		v := url.Values{"path": {p}}
		if hidden {
			v.Set("hidden", "true")
		}
		return "/api/herdr/dirs?" + v.Encode()
	}

	// route: GET /api/herdr/dirs
	got := c.get(q(root, false)).Want(200).Obj()
	want := map[string]any{"path": root, "parent": home, "home": home, "dirs": []any{"A", "a9", "a10", "b", "link", "proj"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list: %v", got)
	}
	if d := c.get(q(root+"/", true)).Want(200).Obj()["dirs"]; !reflect.DeepEqual(d, []any{".hidden", "A", "a9", "a10", "b", "link", "proj"}) {
		t.Fatalf("hidden: %v", d)
	}
	rel, _ := filepath.Rel(home, filepath.Join(root, "proj"))
	if got := c.get(q("  ~/"+rel+"/src/.. ", false)).Want(200).Obj(); got["path"] != filepath.Join(root, "proj") || !reflect.DeepEqual(got["dirs"], []any{"src"}) {
		t.Fatalf("~/: %v", got)
	}
	if got := c.get("/api/herdr/dirs").Want(200).Obj(); got["path"] != home || got["home"] != home {
		t.Fatalf("home: %v", got)
	}
	if got := c.get(q("/", false)).Want(200).Obj(); got["path"] != "/" || got["parent"] != nil {
		t.Fatalf("root: %v", got)
	}
	for _, x := range []struct {
		p    string
		code int
		want map[string]any
	}{
		{"relative", 400, map[string]any{"error": "absolute path required"}},
		{root + "/missing", 404, map[string]any{"error": "ENOENT: no such file or directory, scandir '" + root + "/missing'", "code": "ENOENT"}},
		{root + "/file.txt", 404, map[string]any{"error": "ENOTDIR: not a directory, scandir '" + root + "/file.txt'", "code": "ENOTDIR"}},
	} {
		if got := c.get(q(x.p, false)).Want(x.code).Obj(); !reflect.DeepEqual(got, x.want) {
			t.Errorf("%q: %v", x.p, got)
		}
	}

	// route: POST /api/herdr/dirs
	if got := c.post("/api/herdr/dirs", map[string]any{"path": root, "name": "  new one "}).Want(200).Obj(); got["path"] != filepath.Join(root, "new one") {
		t.Fatalf("make: %v", got)
	}
	if st, err := os.Stat(filepath.Join(root, "new one")); err != nil || !st.IsDir() {
		t.Fatalf("not made: %v", err)
	}
	for _, x := range []struct {
		body map[string]any
		code int
		want map[string]any
	}{
		{map[string]any{"path": root, "name": "new one"}, 409, map[string]any{"error": "EEXIST: file already exists, mkdir '" + root + "/new one'", "code": "EEXIST"}},
		{map[string]any{"path": root}, 400, map[string]any{"error": "not a folder name"}},
		{map[string]any{"path": root, "name": ".."}, 400, map[string]any{"error": "not a folder name"}},
		{map[string]any{"path": root, "name": "a/b"}, 400, map[string]any{"error": "not a folder name"}},
		{map[string]any{"path": "rel", "name": "x"}, 400, map[string]any{"error": "absolute path required"}},
		{map[string]any{"path": root + "/missing", "name": "x"}, 404, map[string]any{"error": "ENOENT: no such file or directory, scandir '" + root + "/missing'", "code": "ENOENT"}},
		{map[string]any{"path": []any{root}, "name": "arr"}, 200, map[string]any{"path": filepath.Join(root, "arr")}},
	} {
		if got := c.post("/api/herdr/dirs", x.body).Want(x.code).Obj(); !reflect.DeepEqual(got, x.want) {
			t.Errorf("%v: %v", x.body, got)
		}
	}
}
