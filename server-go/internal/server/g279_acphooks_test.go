package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
)

// TestG279ACPHooksIdle: while Node is idle, an ACP agent's reported
// context window is stored by Go (the file Node loads when it starts);
// the asks Go does not hold, and all of them with the kill switch, go to
// Node.
func TestG279ACPHooksIdle(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	var mu sync.Mutex
	var ops []string
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ops = append(ops, r.URL.Path)
		mu.Unlock()
		w.Write([]byte(`{"result":null}`))
	}))
	t.Cleanup(node.Close)
	dir := t.TempDir()
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), cfg: Config{DataDir: dir},
		Bridge: nodebridge.New(func() string { return strings.TrimPrefix(node.URL, "http://") }, "s")}
	h := acpHooks{s}
	ctx := context.Background()
	if err := h.ACPHook(ctx, "reported-window", map[string]any{"key": "acp1:m", "window": 200000}, nil); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "reported-context-windows.json"))
	if err != nil || !strings.Contains(string(b), `"acp1:m": {`) || !strings.Contains(string(b), `"window": 200000`) {
		t.Fatalf("file %s %v", b, err)
	}
	// No row broadcaster here: the tool part's state is Node's.
	_ = h.ACPHook(ctx, "message-content", map[string]any{"messageId": "m1", "message": map[string]any{"role": "assistant"}}, nil)
	_ = h.ACPHook(ctx, "approval", map[string]any{"toolName": "Bash"}, nil)
	t.Setenv("ALMA_NODE_ACP_HOOKS", "1")
	_ = h.ACPHook(ctx, "reported-window", map[string]any{"key": "acp1:m", "window": 300000}, nil)
	mu.Lock()
	defer mu.Unlock()
	if len(ops) != 3 {
		t.Fatalf("Node asks %v", ops)
	}
}
