package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/chromerelay"
)

func TestG233ChromeRead(t *testing.T) {
	root := t.TempDir()
	// The packaged layout: lib/server.mjs, lib/node_modules/...
	lib := filepath.Join(root, "app", "lib")
	mod := filepath.Join(lib, readabilityRel)
	if err := os.MkdirAll(filepath.Dir(mod), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mod, []byte("function Readability(){}\nmodule.exports = Readability;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(lib, "server.mjs")

	if src, ok := readabilityFrom(script); !ok || src != "function Readability(){}\nmodule.exports = Readability;\n" {
		t.Fatalf("beside the bundle: %q %v", src, ok)
	}
	// The dev layout: bin/server.mjs with node_modules in the repo root.
	dev := filepath.Join(root, "app", "lib", "bin", "server.mjs")
	if _, ok := readabilityFrom(dev); !ok {
		t.Fatal("a folder above: not found")
	}
	if _, ok := readabilityFrom(filepath.Join(t.TempDir(), "server.mjs")); ok {
		t.Fatal("found where there is none")
	}
	if _, ok := readabilityFrom(""); ok {
		t.Fatal("no script: found")
	}

	var nodeCalls []string
	node := chromerelay.Markdown{
		Convert: func(_ context.Context, html any) (string, error) {
			nodeCalls = append(nodeCalls, "convert")
			if _, ok := html.(string); !ok {
				return "", errors.New("node: not a string")
			}
			return "node md", nil
		},
		Readability: func(context.Context) (string, error) {
			nodeCalls = append(nodeCalls, "readability")
			return "node src", nil
		},
	}
	ctx := context.Background()
	scriptPath := script
	m := chromeReadMarkdown(func() string { return scriptPath }, node)

	md, err := m.Convert(ctx, "<h1>Title</h1><p>Hello <strong>there</strong></p>\n\n\n<table><tr><th>a</th></tr><tr><td>1</td></tr></table>")
	if err != nil {
		t.Fatal(err)
	}
	if want := "# Title\n\nHello **there**\n\n| a |\n| --- |\n| 1 |"; md != want {
		t.Fatalf("markdown %q, want %q", md, want)
	}
	if src, err := m.Readability(ctx); err != nil || src != "function Readability(){}\nmodule.exports = Readability;\n" {
		t.Fatalf("readability %q %v", src, err)
	}
	if len(nodeCalls) != 0 {
		t.Fatalf("Node asked: %v", nodeCalls)
	}

	// Turndown's TypeError (a non-string) stays Node's.
	if _, err := m.Convert(ctx, nil); err == nil || err.Error() != "node: not a string" {
		t.Fatalf("nil html: %v", err)
	}
	// No source Go can find: Node's resolution.
	scriptPath = filepath.Join(t.TempDir(), "server.mjs")
	if src, _ := m.Readability(ctx); src != "node src" {
		t.Fatalf("no source: %q", src)
	}
	if len(nodeCalls) != 2 {
		t.Fatalf("Node calls %v", nodeCalls)
	}

	// Kill switch.
	nodeCalls = nil
	scriptPath = script
	t.Setenv("ALMA_NODE_CHROME_READ", "1")
	if md, _ := m.Convert(ctx, "<p>x</p>"); md != "node md" {
		t.Fatalf("kill switch convert %q", md)
	}
	if src, _ := m.Readability(ctx); src != "node src" {
		t.Fatalf("kill switch readability %q", src)
	}
	if len(nodeCalls) != 2 {
		t.Fatalf("kill switch Node calls %v", nodeCalls)
	}
}
