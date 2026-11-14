package fsbrowse

import (
	"encoding/json"
	"errors"
	"math/rand"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func names(v any) string {
	var out []string
	for _, e := range v.([]any) {
		out = append(out, e.(*jsonx.Object).Val("name").(string))
	}
	return strings.Join(out, ",")
}

func TestBrowse(t *testing.T) {
	if runtime.GOOS == "windows" {
		reg := router.New("")
		Register(reg)
		if _, err := routetest.Do(t, reg, "GET", "/api/fs/browse", ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("windows: want defer, got %v", err)
		}
		return
	}
	home := t.TempDir()
	home, _ = filepath.EvalSymlinks(home)
	t.Setenv("HOME", home)
	reg := router.New("")
	Register(reg)
	for _, d := range []string{"b10", "b9", "B2", ".hidden", "a_dir", "a-dir"} {
		os.Mkdir(filepath.Join(home, d), 0o755)
	}
	os.WriteFile(filepath.Join(home, "file.txt"), []byte("x"), 0o644)
	os.Symlink(filepath.Join(home, "b9"), filepath.Join(home, "link-to-dir"))
	os.Symlink(filepath.Join(home, "gone"), filepath.Join(home, "broken"))

	w, err := routetest.Do(t, reg, "GET", "/api/fs/browse", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(w.Body.String(), `{"path":`) {
		t.Fatalf("key order: %s", w.Body)
	}
	o := routetest.Obj(t, reg, "GET", "/api/fs/browse?path=~", "", 200)
	if o.Val("path") != home || o.Val("home") != home || o.Val("parent") != filepath.Dir(home) || o.Val("truncated") != false {
		t.Fatalf("home listing %v", o)
	}
	if got := names(o.Val("entries")); got != "a_dir,a-dir,B2,b9,b10,link-to-dir" {
		t.Fatalf("entries %s", got)
	}
	if got := names(routetest.Obj(t, reg, "GET", "/api/fs/browse?showHidden=1", "", 200).Val("entries")); !strings.HasPrefix(got, ".hidden,") {
		t.Fatalf("showHidden entries %s", got)
	}
	if got := names(routetest.Obj(t, reg, "GET", "/api/fs/browse?showHidden=yes", "", 200).Val("entries")); strings.Contains(got, ".hidden") {
		t.Fatalf("showHidden=yes shows hidden: %s", got)
	}
	sub := routetest.Obj(t, reg, "GET", "/api/fs/browse?path="+url.QueryEscape(" b9/../b10 "), "", 200)
	if sub.Val("path") != filepath.Join(home, "b10") {
		t.Fatalf("relative path %v", sub.Val("path"))
	}
	if p := routetest.Obj(t, reg, "GET", "/api/fs/browse?path="+url.QueryEscape("~//"), "", 200).Val("path"); p != "/" {
		t.Fatalf("~// resolves to %v", p)
	}
	if root := routetest.Obj(t, reg, "GET", "/api/fs/browse?path=/", "", 200); root.Val("parent") != nil || !root.Has("parent") {
		t.Fatalf("root parent %v", root.Val("parent"))
	}

	cases := []struct {
		path, code, msg string
		status          int
	}{
		{"missing", "ENOENT", "Folder not found: ", 404},
		{"file.txt", "ENOTDIR", "Not a folder: ", 400},
		{"file.txt/x", "ENOTDIR", "Not a folder: ", 400},
	}
	for _, c := range cases {
		e := routetest.Obj(t, reg, "GET", "/api/fs/browse?path="+url.QueryEscape(c.path), "", c.status)
		full := filepath.Join(home, c.path)
		if e.Val("error") != c.msg+full || e.Val("code") != c.code || strings.Join(e.Keys(), ",") != "error,code" {
			t.Fatalf("%s: %v", c.path, e)
		}
	}

	os.Mkdir(filepath.Join(home, "café"), 0o755)
	for _, target := range []string{"/api/fs/browse", "/api/fs/browse?path[a]=x"} {
		if _, err := routetest.Do(t, reg, "GET", target, ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: want defer, got %v", target, err)
		}
	}
}

// TestCollatorMatchesNode sorts random printable-ASCII names with Node's
// localeCompare (when node is on PATH) and with Go's collator.
func TestCollatorMatchesNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not on PATH")
	}
	seed := int64(1)
	if v, err := strconv.ParseInt(os.Getenv("FSBROWSE_SEED"), 10, 64); err == nil {
		seed = v // more orders: FSBROWSE_SEED=n go test -run Collator
	}
	rng := rand.New(rand.NewSource(seed))
	const alphabet = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~"
	pick := "aAbB01923_-. ~"
	var in []string
	for i := 0; i < 3000; i++ {
		n := 1 + rng.Intn(6)
		var b strings.Builder
		for j := 0; j < n; j++ {
			src := alphabet
			if rng.Intn(2) == 0 {
				src = pick
			}
			b.WriteByte(src[rng.Intn(len(src))])
		}
		in = append(in, b.String())
	}
	sort.Strings(in) // libuv's readdir order
	js, _ := json.Marshal(in)
	cmd := exec.Command(node, "-e", `const a=JSON.parse(require('fs').readFileSync(0,'utf8'));a.sort((x,y)=>x.localeCompare(y,undefined,{numeric:true,sensitivity:'base'}));process.stdout.write(JSON.stringify(a))`)
	cmd.Stdin = strings.NewReader(string(js))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	got := append([]string(nil), in...)
	if !sortNames(got) {
		t.Fatal("sortNames refused")
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order differs at %d: go %q, node %q (context go %q node %q)", i, got[i], want[i], got[max(0, i-3):min(len(got), i+3)], want[max(0, i-3):min(len(want), i+3)])
		}
	}
}
