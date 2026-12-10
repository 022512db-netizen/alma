package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
)

// TestG253CUHelperPath: with Node up, the helper's path is Go's (no bridge
// call); the kill switch asks Node again. Windows has no Node paths, so
// Node answers there as before.
func TestG253CUHelperPath(t *testing.T) {
	root := t.TempDir()
	helper := filepath.Join(root, "AlmaComputerUse")
	script := filepath.Join(root, "out", "server.mjs")
	for _, f := range []string{helper, script} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var asked atomic.Int32
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/__alma_go/computer-use/daemon" {
			t.Errorf("path %s", r.URL.Path)
		}
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"helper_path":"from-node","socket_path":null,"error":null,"failure":null}`))
	}))
	defer node.Close()
	s := &Server{
		Child:      nodechild.New(nodechild.Config{}), // not lazy: Node is up
		nodeScript: script,
		nodeEnv:    []string{"ALMA_APP_PATH=" + filepath.Join(root, "app"), "ALMA_TEST_COMPUTER_USE_HELPER=" + helper},
		Bridge:     nodebridge.New(func() string { return strings.TrimPrefix(node.URL, "http://") }, "s"),
	}
	ctx := context.Background()
	if s.nodeIdle() {
		t.Fatal("idle")
	}
	d, err := s.computerUseDaemon(ctx, false)
	want, wantAsked := helper, int32(0)
	if runtime.GOOS == "windows" {
		want, wantAsked = "from-node", 1
	}
	if err != nil || d.HelperPath == nil || *d.HelperPath != want || asked.Load() != wantAsked {
		t.Fatalf("Node up: %+v %v asked %d", d, err, asked.Load())
	}
	t.Setenv("ALMA_NODE_CU_HELPER_PATH", "1")
	asked.Store(0)
	d, err = s.computerUseDaemon(ctx, false)
	if err != nil || d.HelperPath == nil || *d.HelperPath != "from-node" || asked.Load() != 1 {
		t.Fatalf("kill switch: %+v %v asked %d", d, err, asked.Load())
	}
}
