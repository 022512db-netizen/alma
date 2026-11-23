package sidecar

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// alma-releases#561: a bundle with the Go server launches it with no Args and
// hands it Node in env; client-only mode reads settings through that Node.
func TestGd1NodeOfGoServerBundle(t *testing.T) {
	dir := t.TempDir()
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	for _, f := range []string{"runtime/node" + exe, "lib/server.mjs", "go/alma-server" + exe} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ALMA_GO_SERVER", "")
	l := resolveBundle(dir)
	if l == nil || len(l.Args) != 0 {
		t.Fatalf("want a Go-server launch with no args, got %+v", l)
	}
	n, err := gd1NodeOf(l)
	if err != nil {
		t.Fatalf("gd1NodeOf: %v", err)
	}
	if n.Require != filepath.Join(dir, "lib", "server.mjs") || filepath.Base(filepath.Dir(n.Name)) != "runtime" {
		t.Fatalf("got %+v", n)
	}

	t.Setenv("ALMA_GO_SERVER", "0")
	if n, err := gd1NodeOf(resolveBundle(dir)); err != nil || n.Require != filepath.Join(dir, "lib", "server.mjs") {
		t.Fatalf("node-only bundle: %+v %v", n, err)
	}
	if _, err := gd1NodeOf(&Launch{Name: "bin/alma-server"}); err == nil {
		t.Fatal("a launcher without Node must still say so")
	}
}
