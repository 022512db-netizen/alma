package turns

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type steerShellBridge struct {
	noNodeBridge
	release   chan struct{}
	calls     atomic.Int32
	lastTurn  atomic.Value
	lastCall  atomic.Value
	activated chan struct{}
}

func (b *steerShellBridge) TurnTool(ctx context.Context, _ nodebridge.TurnToolRequest) (*nodebridge.TurnToolResponse, error) {
	select {
	case <-b.release:
		return &nodebridge.TurnToolResponse{Output: json.RawMessage(`{"promoted":true}`)}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (b *steerShellBridge) TurnShellSteer(_ context.Context, turnID, toolCallID string) (bool, int, error) {
	b.lastTurn.Store(turnID)
	b.lastCall.Store(toolCallID)
	n := b.calls.Add(1)
	if n == 1 {
		// Simulate Node still building the shell before activeCalls tracks toolCallID.
		return false, 0, nil
	}
	if n == 2 {
		close(b.activated)
	}
	return true, 1, nil
}

func TestLocalBridgeTurnToolPromotesShellOnSteer(t *testing.T) {
	origPoll := taskSteerPoll
	taskSteerPoll = 10 * time.Millisecond
	t.Cleanup(func() { taskSteerPoll = origPoll })

	var hasSteer atomic.Bool
	sb := &steerShellBridge{release: make(chan struct{}), activated: make(chan struct{})}
	tr := nodeLessTurn(t, nil, t.TempDir())
	tr.p.ToolShell = &nodebridge.TurnToolShell{ThreadID: "th", Model: "p:m", MessageStorageID: "th--a"}
	tr.r.Bridge = sb
	tr.r.SteerQueue = func(threadID string) []string {
		if threadID == "th" && hasSteer.Load() {
			return []string{"s1"}
		}
		return nil
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := localBridge{tr}.TurnTool(context.Background(), nodebridge.TurnToolRequest{
			TurnID: "tu", ToolCallID: "tc-1", ToolName: "Task",
		})
		errCh <- err
	}()

	time.Sleep(35 * time.Millisecond)
	if got := sb.calls.Load(); got != 0 {
		t.Fatalf("TurnShellSteer called %d times before steer was queued", got)
	}

	hasSteer.Store(true)
	select {
	case <-sb.activated:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for TurnShellSteer active=true (calls=%d)", sb.calls.Load())
	}
	// Once active=true is returned, the watcher must stop polling.
	time.Sleep(40 * time.Millisecond)
	if got := sb.calls.Load(); got != 2 {
		t.Fatalf("TurnShellSteer calls = %d, want 2 (retry once then stop)", got)
	}
	if sb.lastTurn.Load() != "tu" || sb.lastCall.Load() != "tc-1" {
		t.Fatalf("unexpected TurnShellSteer args: %v %v", sb.lastTurn.Load(), sb.lastCall.Load())
	}

	close(sb.release)
	if err := <-errCh; err != nil {
		t.Fatalf("TurnTool returned error: %v", err)
	}
}
