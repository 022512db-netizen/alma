package turns

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// fakeBash is the bridge for native Bash tests. It builds on every OS: the
// Bash gate tests (bash_gate_test.go) use it on Windows too.
type fakeBash struct {
	*fakeBridge
	mu   sync.Mutex
	ops  []nodebridge.TurnBashRequest
	gate func(nodebridge.TurnBashRequest) *nodebridge.TurnBashResponse
}

func (f *fakeBash) TurnBash(_ context.Context, req nodebridge.TurnBashRequest) (*nodebridge.TurnBashResponse, error) {
	f.mu.Lock()
	f.ops = append(f.ops, req)
	gate := f.gate
	f.mu.Unlock()
	switch req.Op {
	case "gate":
		if gate != nil {
			return gate(req), nil
		}
		return &nodebridge.TurnBashResponse{Allowed: true}, nil
	case "end":
		return &nodebridge.TurnBashResponse{InjectedParts: []byte(`[]`)}, nil
	case "filter":
		out := make([]string, len(req.Texts))
		for i, t := range req.Texts {
			var keep []string
			for _, l := range strings.Split(t, "\n") {
				if strings.Contains(strings.ToLower(l), strings.ToLower(req.Filter)) {
					keep = append(keep, l)
				}
			}
			out[i] = strings.Join(keep, "\n")
		}
		return &nodebridge.TurnBashResponse{Texts: out}, nil
	}
	return &nodebridge.TurnBashResponse{}, nil
}

func (f *fakeBash) opsOf(op string) []nodebridge.TurnBashRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []nodebridge.TurnBashRequest
	for _, r := range f.ops {
		if r.Op == op {
			out = append(out, r)
		}
	}
	return out
}

func newBashTestTurn(t *testing.T) (*turn, *fakeBash, string) {
	t.Helper()
	root := t.TempDir()
	b := &fakeBash{fakeBridge: newFakeBridge()}
	tr := &turn{r: &Runner{Bridge: b}, p: &nodebridge.TurnPrepareResponse{TurnID: "turn1", ThreadID: "thread1",
		NativeTools: &nodebridge.TurnNativeTools{Root: root, TurnMCPDirect: nodebridge.TurnMCPDirect{TimeoutMs: 300000, LongTimeoutMs: 600000, MaxTimeoutMs: 600000},
			Bash: &nodebridge.TurnNativeBash{Shell: "/bin/bash", ShellArgs: []string{"-c"}, Env: map[string]string{"PATH": os.Getenv("PATH"), "HOME": root}, ScratchDir: root}}},
		modelOutputs: map[string]*provider.ToolResultOutput{}, approvals: map[string]*jsjson.Object{}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tr.ctx, tr.cancel = ctx, cancel
	return tr, b, root
}
