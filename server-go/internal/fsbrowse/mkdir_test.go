package fsbrowse

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestMkdir(t *testing.T) {
	reg := router.New("")
	Register(reg)
	if runtime.GOOS == "windows" {
		if _, err := routetest.Do(t, reg, "POST", "/api/fs/mkdir", `{"name":"a"}`); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("windows: want defer, got %v", err)
		}
		return
	}
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	os.WriteFile(filepath.Join(home, "file.txt"), []byte("x"), 0o644)
	want := func(body string, status int, out string) {
		t.Helper()
		w, err := routetest.Do(t, reg, "POST", "/api/fs/mkdir", body)
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if w.Code != status || strings.TrimSpace(w.Body.String()) != out {
			t.Fatalf("%s: %d %s, want %d %s", body, w.Code, w.Body, status, out)
		}
	}
	js := func(s string) string { b, _ := jsonMarshal(s); return b }
	want(``, 400, `{"error":"A folder name is required.","code":"EINVAL"}`)
	want(`{"name":"  "}`, 400, `{"error":"A folder name is required.","code":"EINVAL"}`)
	want(`{"name":3}`, 400, `{"error":"A folder name is required.","code":"EINVAL"}`)
	want(`{"name":" .. "}`, 400, `{"error":"Not a valid folder name: ..","code":"EINVAL"}`)
	want(`{"name":"a/b"}`, 400, `{"error":"Not a valid folder name: a/b","code":"EINVAL"}`)
	long := strings.Repeat("é", 128)
	want(`{"name":"`+long+`"}`, 400, `{"error":"Not a valid folder name: `+long+`","code":"EINVAL"}`)
	want(`{"name":"a","parent":"This PC"}`, 400, `{"error":"Choose a drive or a folder in it.","code":"EINVAL"}`)
	want(`{"name":" new one "}`, 201, `{"path":`+js(filepath.Join(home, "new one"))+`}`)
	if st, err := os.Stat(filepath.Join(home, "new one")); err != nil || !st.IsDir() {
		t.Fatalf("not made: %v", err)
	}
	want(`{"name":"new one","parent":"~"}`, 409, `{"error":"Already exists: new one","code":"EEXIST"}`)
	want(`{"name":"x","parent":" ~/new one/../new one "}`, 201, `{"path":`+js(filepath.Join(home, "new one", "x"))+`}`)
	want(`{"name":"x","parent":"gone"}`, 404, `{"error":"Folder not found: `+filepath.Join(home, "gone")+`","code":"ENOENT"}`)
	want(`{"name":"x","parent":"file.txt"}`, 400, `{"error":"Not a folder: `+filepath.Join(home, "file.txt")+`","code":"ENOTDIR"}`)
	want(`{"name":"x","parent":"file.txt/y"}`, 400, `{"error":"Not a folder: `+filepath.Join(home, "file.txt", "y")+`","code":"ENOTDIR"}`)
	want(`{"name":"x","parent":7}`, 201, `{"path":`+js(filepath.Join(home, "x"))+`}`)
	for _, body := range []string{`[]`, `{"name":"\uD800"}`, "{\"name\":\"\xff\"}", `{"name":"a","parent":"b\u0000"}`} {
		if _, err := routetest.Do(t, reg, "POST", "/api/fs/mkdir", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: want defer, got %v", body, err)
		}
	}
	if os.Getuid() != 0 {
		ro := filepath.Join(home, "ro")
		os.Mkdir(ro, 0o555)
		t.Cleanup(func() { os.Chmod(ro, 0o755) })
		want(`{"name":"x","parent":"ro"}`, 403, `{"error":"No permission to create a folder in: `+ro+`","code":"EACCES"}`)
	}
}

func jsonMarshal(s string) (string, error) {
	b, err := json.Marshal(s)
	return string(b), err
}
