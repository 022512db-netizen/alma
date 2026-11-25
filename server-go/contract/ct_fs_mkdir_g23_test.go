//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestCtFsMkdirG23: POST /api/fs/mkdir (the phone's new-project picker)
// answers as Node's in every mode, and a lazy go server wakes no Node for
// it. Run alone on a fresh lazy server Node never starts:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtFsMkdirG23$' sh scripts/contract.sh go
func TestCtFsMkdirG23(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix paths")
	}
	c := newClient(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	readLog := func() string {
		b, _ := os.ReadFile(logf)
		return string(b)
	}
	woke := strings.Count(readLog(), "[GoLazy] wake")
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644)
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	for _, k := range []struct {
		body   map[string]any
		status int
		want   string
	}{
		{map[string]any{}, 400, `{"error":"A folder name is required.","code":"EINVAL"}`},
		{map[string]any{"name": " .. ", "parent": root}, 400, `{"error":"Not a valid folder name: ..","code":"EINVAL"}`},
		{map[string]any{"name": "a/b", "parent": root}, 400, `{"error":"Not a valid folder name: a/b","code":"EINVAL"}`},
		{map[string]any{"name": strings.Repeat("é", 128), "parent": root}, 400, `{"error":"Not a valid folder name: ` + strings.Repeat("é", 128) + `","code":"EINVAL"}`},
		{map[string]any{"name": "a", "parent": "This PC"}, 400, `{"error":"Choose a drive or a folder in it.","code":"EINVAL"}`},
		{map[string]any{"name": " new one ", "parent": " " + root + " "}, 201, `{"path":` + q(filepath.Join(root, "new one")) + `}`},
		{map[string]any{"name": "new one", "parent": root}, 409, `{"error":"Already exists: new one","code":"EEXIST"}`},
		{map[string]any{"name": "x", "parent": root + "/new one/../new one"}, 201, `{"path":` + q(filepath.Join(root, "new one", "x")) + `}`},
		{map[string]any{"name": "x", "parent": root + "/gone"}, 404, `{"error":` + q("Folder not found: "+root+"/gone") + `,"code":"ENOENT"}`},
		{map[string]any{"name": "x", "parent": root + "/file.txt"}, 400, `{"error":` + q("Not a folder: "+root+"/file.txt") + `,"code":"ENOTDIR"}`},
		{map[string]any{"name": "x", "parent": root + "/file.txt/y"}, 400, `{"error":` + q("Not a folder: "+root+"/file.txt/y") + `,"code":"ENOTDIR"}`},
	} {
		got := c.post("/api/fs/mkdir", k.body)
		if b := strings.TrimSpace(string(got.Body)); got.Status != k.status || b != k.want {
			t.Fatalf("%v: %d %s, want %d %s", k.body, got.Status, b, k.status, k.want)
		}
	}
	for _, d := range []string{"new one", "new one/x"} {
		if st, err := os.Stat(filepath.Join(root, d)); err != nil || !st.IsDir() {
			t.Fatalf("%s not made: %v", d, err)
		}
	}
	if lazy {
		if w := strings.Count(readLog(), "[GoLazy] wake"); w != woke {
			t.Errorf("lazy: %d Node wake(s) for mkdir", w-woke)
		}
	}
	if fresh {
		g21NoNode(t, logf, "fs mkdir")
	}
}
