package server

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestG22ResolveBunPath(t *testing.T) {
	dir := t.TempDir()
	touch := func(p string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	name := "bun"
	if runtime.GOOS == "windows" {
		name = "bun.exe"
	}
	res := filepath.Join(dir, "resources")
	app := filepath.Join(dir, "app", "inner")
	if got := resolveBunPath(res, app, "", 0); got != "" {
		t.Fatalf("none: %q", got)
	}
	up := touch(filepath.Join(dir, "app", "vendor", "bun", nodePlatformArch(), name))
	if got := resolveBunPath(res, app, "", 0); got != up {
		t.Fatalf("../vendor: %q", got)
	}
	vend := touch(filepath.Join(app, "vendor", "bun", nodePlatformArch(), name))
	if got := resolveBunPath(res, app, "", 0); got != vend {
		t.Fatalf("vendor: %q", got)
	}
	bundled := touch(filepath.Join(res, "bun", name))
	if got := resolveBunPath(res, app, "", 0); got != bundled {
		t.Fatalf("bundled: %q", got)
	}
	if got := resolveBunPath("", app, "", 0); got != vend {
		t.Fatalf("no resources: %q", got)
	}
	fake := touch(filepath.Join(dir, "fake-bun"))
	if got := resolveBunPath(res, app, fake, 0); got != fake {
		t.Fatalf("test path: %q", got)
	}
	if got := resolveBunPath(res, app, filepath.Join(dir, "gone"), 0); got != "" {
		t.Fatalf("missing test path: %q", got)
	}
	if runtime.GOOS == "darwin" {
		if got := resolveBunPath(res, app, "", 21); got != "" {
			t.Fatalf("macOS 12: %q", got)
		}
		if got := resolveBunPath(res, app, "", 22); got != bundled {
			t.Fatalf("macOS 13: %q", got)
		}
	}
}
