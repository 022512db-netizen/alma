package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/llmproxy"
)

// TestG271ProxyRuntime: the SDK headers' runtime is the bundled Node's
// VERSION file; a bare "node" (a dev build) has none.
func TestG271ProxyRuntime(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "VERSION"), []byte("alma-server 0.4.1\nnode v22.23.4\nabi 127\nplatform darwin/arm64\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{nodeBin: filepath.Join(dir, "bin", "node")}
	rt, ok := s.proxyPreparer().Runtime()
	if !ok || rt != (llmproxy.Runtime{NodeVersion: "v22.23.4", GOOS: "darwin", GOARCH: "arm64"}) {
		t.Fatalf("%v %v", rt, ok)
	}
	for _, bin := range []string{"node", filepath.Join(t.TempDir(), "bin", "node")} {
		if _, ok := (&Server{nodeBin: bin}).proxyPreparer().Runtime(); ok {
			t.Errorf("%s: a runtime", bin)
		}
	}
	if (&Server{}).proxyPreparer().ACP() != nil {
		t.Error("ACP while Node owns it")
	}
}
