package turns

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type g252fBridge struct{ plain, feed []string }

func (b *g252fBridge) TurnBash(_ context.Context, req nodebridge.TurnBashRequest) (*nodebridge.TurnBashResponse, error) {
	b.plain = append(b.plain, req.Op)
	return &nodebridge.TurnBashResponse{}, nil
}

func (b *g252fBridge) TurnBashFeed(_ context.Context, req nodebridge.TurnBashRequest) (*nodebridge.TurnBashResponse, error) {
	b.feed = append(b.feed, req.Op)
	return &nodebridge.TurnBashResponse{}, nil
}

// TestG252fShellFeed: a shell's start and end reach Node's bridge as its
// feed call, through a subagent's bridge too; the other notices stay
// TurnBash.
func TestG252fShellFeed(t *testing.T) {
	nb := &g252fBridge{}
	ctx := context.Background()
	for _, op := range []string{"shell-start", "done", "shell-end", "consumed"} {
		_, _ = bashFeedCall(ctx, nb, nodebridge.TurnBashRequest{Op: op})
	}
	sub := &subagentBridge{parent: nb}
	_, _ = sub.TurnBash(ctx, nodebridge.TurnBashRequest{Op: "shell-end"})
	if len(nb.feed) != 3 || nb.feed[0] != "shell-start" || nb.feed[1] != "shell-end" || nb.feed[2] != "shell-end" ||
		len(nb.plain) != 2 || nb.plain[0] != "done" || nb.plain[1] != "consumed" {
		t.Fatalf("feed %v plain %v", nb.feed, nb.plain)
	}
}
