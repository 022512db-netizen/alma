package turns

import (
	"context"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// setCompaction keeps the running stream's mid-turn compaction, for the end
// of a turn that hands over no outcome (a stop, an error).
func (t *turn) setCompaction(c *midTurnCompaction) {
	t.mu.Lock()
	t.compaction = c
	t.mu.Unlock()
}

// keepCutShortCompaction writes the live compaction of a turn that was
// stopped, or failed for good, as localSuccess writes a finished turn's. A
// long turn that compacted itself along the way holds its summary only in
// the model's messages until it ends; ending any other way than well, the
// turn dropped it, so the next message carried the whole turn again, as the
// tool calls left it: a chat at 60% of its window jumped to 400% after one
// interruption (Discord: tangcuyu; postmortem/412).
func (t *turn) keepCutShortCompaction(ctx context.Context, req nodebridge.TurnFinishRequest, resp *nodebridge.TurnFinishResponse) {
	if req.Outcome != nil && req.CapturedError == nil && !t.isAborted() {
		return // ended well: localSuccess wrote it
	}
	if t.localRetry != nil || (resp != nil && resp.Retry != "") {
		return // goes on in another attempt
	}
	t.mu.Lock()
	c := t.compaction
	t.mu.Unlock()
	if c == nil || t.storageID == "" {
		return
	}
	live := c.liveCompaction()
	if live == nil || t.localTakenOver() {
		return
	}
	t.persistLiveCompaction(ctx, live, t.storageID, true)
}
