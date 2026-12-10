package turns

// G28a: a Node-less turn's native Bash ops (localBridge.TurnBash). The ops
// that need Node's turn — the tool output stream and the gate's part
// updates — are answered here, as the bash streaming context Node sets up
// for a turn (server.ts setBashStreamingContextForThread) would: one
// message_delta per chunk with the turn's own bashDeltaSeq, and the
// watchdog reset hooks.onActivity does. "end" has no parts queued for Go's
// row (a send-photo for the thread is Node's, B97). "gate" is Node's
// (bashGate runs the whole call on Node instead). The background shells'
// notices are Go's while Node is idle (G28b, Runner.BgShells); the other
// host ops wake Node and run there: a filter or pr Go left (G30).

import (
	"context"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

var _ BashBridge = localBridge{}

func (b localBridge) TurnBash(ctx context.Context, req nodebridge.TurnBashRequest) (*nodebridge.TurnBashResponse, error) {
	t := b.t
	switch req.Op {
	case "gate":
		return nil, ErrNodeLess
	case "end":
		return &nodebridge.TurnBashResponse{}, nil
	case "stream":
		t.resetWatchdog()
		chunk := jsjson.NewObject()
		if req.Stdout != "" {
			chunk.Set("stdout", req.Stdout)
		}
		if req.Stderr != "" {
			chunk.Set("stderr", req.Stderr)
		}
		t.bashDelta(ctx, "tool_output_streaming", req.ToolCallID, "stream", chunk)
		return &nodebridge.TurnBashResponse{}, nil
	case "part":
		t.resetWatchdog()
		t.bashDelta(ctx, "part_update", req.ToolCallID, "updates", req.Updates)
		if req.Stderr != "" {
			t.bashDelta(ctx, "tool_output_streaming", req.ToolCallID, "stream", jsjson.Obj("stderr", req.Stderr))
		}
		return &nodebridge.TurnBashResponse{}, nil
	}
	switch req.Op {
	case "done", "consumed", "shell-start", "shell-end":
		// G28b: while Node is idle the shells' bookkeeping and the resume
		// their completion queues are Go's (server/g28_bgresume.go).
		if h := t.r.BgShells; h != nil && h(req) {
			return &nodebridge.TurnBashResponse{}, nil
		}
	}
	nb, ok := t.r.Bridge.(BashBridge)
	if !ok || t.r.Bridge == nil {
		return nil, ErrNodeLess
	}
	if req.Op == "consumed" {
		// Marks a shell Node tracks as read: one Go ran is not Node's.
		return nb.TurnBash(ctx, req)
	}
	if shellFeed(req.Op) && t.r.BgShells != nil {
		// G252f: Node is up (BgShells took it otherwise); its count needs
		// no wake of its own.
		return bashFeedCall(ctx, nb, req)
	}
	if need := t.r.NeedNode; need != nil {
		if err := need(ctx, "go turn bash "+req.Op); err != nil {
			return nil, err
		}
	}
	return nb.TurnBash(ctx, req)
}

// bashDelta broadcasts one of the Bash tool's deltas for the turn's row
// (broadcastBashDelta: partIndex -1, the call found by its id).
func (t *turn) bashDelta(ctx context.Context, typ, toolCallID, key string, v any) {
	if t.r.Threads == nil {
		return
	}
	mid, tid := t.messageStorageID(), t.p.ThreadID
	d := jsjson.Obj("type", typ, "messageId", mid, "threadId", tid, "seq", float64(t.bashSeq.Add(1)),
		"partIndex", float64(-1), "toolCallId", toolCallID)
	d.Set(key, v)
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), broadcastTimeout)
	defer cancel()
	_ = t.r.Threads.Broadcast(bctx, "message_delta", jsjson.Obj("messageId", mid, "threadId", tid, "deltas", []any{d}), nil)
}
