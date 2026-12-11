package server

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// G295: the child's paths on Windows, from fake installs in a temp dir
// (empty files: nothing here is ever run).
func TestG295NodePathsWin(t *testing.T) {
	t.Setenv("ALMA_NODE_WIN_PATHS", "")
	root := t.TempDir()
	script := filepath.Join(root, "app", "server", "server.mjs")
	touch(t, script)
	res := filepath.Join(root, "app", "resources")
	touch(t, filepath.Join(res, "bun", "bun.exe"))
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{nodeScript: script, nodeEnv: []string{"Path=x"}}
	p, ok := s.nodePathsWin()
	if !ok || p.Dirname != filepath.Dir(script) || p.ResourcesPath != res || p.AppPath != wd {
		t.Fatalf("paths %+v %v", p, ok)
	}

	other := filepath.Join(root, "res2")
	s.nodeEnv = []string{"alma_resources_path=" + filepath.Join(root, "nope"), "Alma_Resources_Path=" + other, "alma_app_path=" + filepath.Join(root, "ap")}
	if p, ok = s.nodePathsWin(); !ok || p.ResourcesPath != "" || p.AppPath != filepath.Join(root, "ap") {
		t.Fatalf("missing resources dir: %+v", p)
	}
	if err := os.MkdirAll(other, 0o777); err != nil {
		t.Fatal(err)
	}
	if p, _ = s.nodePathsWin(); p.ResourcesPath != other {
		t.Fatalf("resources %q, want the last of the name", p.ResourcesPath)
	}

	t.Setenv("ALMA_NODE_WIN_PATHS", "1")
	if _, ok := s.nodePathsWin(); ok {
		t.Fatal("kill switch")
	}
	t.Setenv("ALMA_NODE_WIN_PATHS", "")
	if _, ok := (&Server{}).nodePathsWin(); ok {
		t.Fatal("no script")
	}

	if runtime.GOOS != "windows" {
		return
	}
	s.nodeEnv = []string{"alma_test_bun_path=" + filepath.Join(res, "bun", "bun.exe")}
	p, getenv, ok := s.nodePathsOS()
	if !ok || p.ResourcesPath != res {
		t.Fatalf("nodePathsOS %+v %v", p, ok)
	}
	if got := resolveBunPath(p.ResourcesPath, p.AppPath, getenv("ALMA_TEST_BUN_PATH"), 0); got != filepath.Join(res, "bun", "bun.exe") {
		t.Fatalf("bun %q", got)
	}
	if got := resolveBunPath(res, wd, "", 0); got != filepath.Join(res, "bun", "bun.exe") {
		t.Fatalf("bundled bun %q", got)
	}
}
