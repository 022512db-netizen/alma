package workspaces

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFindHTMLFiles(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"index.html":               "",
		"b.htm":                    "",
		"a.HTML":                   "",
		"x.html.txt":               "",
		"docs/z.html":              "",
		"docs/deep/y.html":         "",
		"docs/deep/deeper/no.html": "",
		".hidden/no.html":          "",
		"node_modules/no.html":     "",
		"A/first.html":             "",
	})
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(root, "docs"), filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "index.html"), filepath.Join(root, "l.html")); err != nil {
			t.Fatal(err)
		}
	}
	got, ok := findHTMLFiles(root, root, 3)
	want := []string{"A/first.html", "b.htm", "docs/deep/y.html", "docs/z.html", "index.html"}
	for i := range want {
		want[i] = filepath.FromSlash(want[i])
	}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %q", ok, got)
	}
	if got, ok := findHTMLFiles(filepath.Join(root, "missing"), filepath.Join(root, "missing"), 3); !ok || got != nil {
		t.Fatalf("missing dir: %v %v", ok, got)
	}
}

func TestDetectProjectType(t *testing.T) {
	cases := []struct {
		files map[string]string
		typ   string
		port  int
	}{
		{map[string]string{"package.json": `{"dependencies":{"vite":"5"}}`}, "bun-vite", 5173},
		{map[string]string{"package.json": `{"devDependencies":{"vite":"5"},"scripts":{"dev":"x"}}`}, "bun-vite", 5173},
		{map[string]string{"package.json": `{"dependencies":{"vite":"5"},"devDependencies":{"vite":""},"scripts":{"dev":"x"}}`}, "bun-dev", 3000},
		{map[string]string{"package.json": `{"dependencies":"vite","scripts":{"dev":1}}`}, "bun-dev", 3000},
		{map[string]string{"package.json": `{"scripts":{"dev":""}}`}, "unknown", 3000},
		{map[string]string{"package.json": `null`, "index.html": ""}, "static", 3000},
		{map[string]string{"package.json": "\ufeff{\"scripts\":{\"dev\":\"x\"}}"}, "unknown", 3000},
		{map[string]string{"package.json": `{"scripts":["dev"]}`, "a/b.html": ""}, "static", 3000},
		{map[string]string{"package.json/x": "", "index.html/x": ""}, "static", 3000},
		{map[string]string{}, "unknown", 3000},
	}
	for i, c := range cases {
		root := t.TempDir()
		writeFiles(t, root, c.files)
		typ, command, port, ok := detectProjectType(root)
		wantCmd := ""
		if c.typ == "bun-vite" || c.typ == "bun-dev" {
			wantCmd = "bun"
		}
		if !ok || typ != c.typ || port != c.port || command != wantCmd {
			t.Fatalf("case %d: %v %s %q %d", i, ok, typ, command, port)
		}
	}
}
