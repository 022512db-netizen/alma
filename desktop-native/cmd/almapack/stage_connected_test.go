package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStageConnected: the package carries connected.html and its assets
// in <res>/renderer, which is Contents/Resources/renderer on macOS and
// resources/renderer next to Alma.exe/alma elsewhere: where
// internal/app/handoff_window.go looks. Without it desktop → desktop
// remote connection fails with "The project handoff page (connected.html)
// is missing from this build of Alma."
func TestStageConnected(t *testing.T) {
	repo := t.TempDir()
	write := func(rel, s string) {
		f := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := &packer{repo: repo}
	res := filepath.Join(t.TempDir(), "Alma.app", "Contents", "Resources")

	if err := p.stageConnected(res); err == nil || !strings.Contains(err.Error(), "connected.html") {
		t.Fatalf("no build of the page: err = %v, want an error naming connected.html", err)
	}
	if err := p.ensureConnected(); err == nil {
		t.Fatal("ensureConnected: a repo with neither the page nor build:connected must fail")
	}

	write("out/connected/connected.html", `<script type="module" src="./assets/connected-x.js"></script>`)
	write("out/connected/assets/connected-x.js", "boot()")
	write("out/connected/fonts/a.woff2", "font")
	if err := p.ensureConnected(); err != nil {
		t.Fatalf("ensureConnected with a build: %v", err)
	}
	if err := p.stageConnected(res); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"connected.html", "assets/connected-x.js", "fonts/a.woff2"} {
		if _, err := os.Stat(filepath.Join(res, "renderer", filepath.FromSlash(rel))); err != nil {
			t.Errorf("not staged: renderer/%s: %v", rel, err)
		}
	}
}

// TestBuildConnectedScript: almapack builds the page with the repo's
// build:connected script.
func TestBuildConnectedScript(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "connected.html")); err != nil {
		t.Skip("not in the Alma repo")
	}
	if !k2HasScript(repo, "build:connected") {
		t.Error("package.json has no build:connected script")
	}
	b, err := os.ReadFile(filepath.Join(repo, "vite.connected.config.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "'"+connectedOut+"'") {
		t.Errorf("vite.connected.config.ts does not build into %s", connectedOut)
	}
}
