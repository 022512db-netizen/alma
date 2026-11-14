package activity

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRealPathWithin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX paths")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "r")
	if err := os.MkdirAll(filepath.Join(root, "in"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "in"), filepath.Join(root, "inner")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base, filepath.Join(root, "esc")); err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		root:                   true,
		root + "/":             true,
		root + "/in/new/x.png": true,
		root + "/inner/x.png":  true,
		root + "/esc/x.png":    false,
		root + "/esc":          false,
		root + "/../r2/x":      false,
		base + "/r-evil":       false,
		root + "/a/../../r/in": true,
	}
	for p, want := range cases {
		got, ok, err := realPathWithin(root, p)
		if err != nil || ok != want {
			t.Fatal(p, ok, err)
		}
		if ok && got != filepath.Clean(p) {
			t.Fatal(p, got)
		}
	}
	if _, ok, err := realPathWithin("/", "/anything"); !ok || err != nil {
		t.Fatal(ok, err)
	}
}
