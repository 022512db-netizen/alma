package turns

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// A turn that compacted itself along the way keeps that compaction however
// it ends: a stop, the watchdog and an error dropped it, and the next
// message carried the whole turn again (Discord: tangcuyu; postmortem/412).
func TestCutShortTurnKeepsItsCompaction(t *testing.T) {
	live := json.RawMessage(`{"summary":"S","originalTokens":9000,"compactedTokens":1000,"compactedCount":2,"anchorToolCallId":"c1","keepFromStep":1}`)
	fail := &nodebridge.TurnError{Message: "bad thing", Name: "Error"}
	for _, c := range []struct {
		name string
		set  func(tr *turn)
		req  nodebridge.TurnFinishRequest
		want int
	}{
		{name: "stopped by the user", set: func(tr *turn) {
			tr.r.turns = map[string]*turn{"tu": tr}
			if !tr.r.StopLocal("tu") {
				t.Fatal("not stopped")
			}
		}, want: 1},
		{name: "stopped by the watchdog", set: func(tr *turn) { tr.localAbortReason = "idle"; tr.abort() }, want: 1},
		{name: "failed", req: nodebridge.TurnFinishRequest{Error: fail}, want: 1},
		{name: "ended on a stream error", req: nodebridge.TurnFinishRequest{CapturedError: fail,
			Outcome: &nodebridge.TurnOutcome{MessageStorageID: "th--a", TotalUsage: usageJSON(5000), LiveCompaction: live}}, want: 1},
		{name: "ended well: once, by localSuccess", req: nodebridge.TurnFinishRequest{
			Outcome: &nodebridge.TurnOutcome{MessageStorageID: "th--a", TotalUsage: usageJSON(5000), LiveCompaction: live,
				AllSteps: json.RawMessage(`[{"finishReason":"stop"}]`)}}, want: 1},
		{name: "tried again", set: func(tr *turn) { tr.localRetry = &localRetryPlan{} }, req: nodebridge.TurnFinishRequest{Error: fail}},
		{name: "no compaction", set: func(tr *turn) { tr.setCompaction(&midTurnCompaction{}) }, req: nodebridge.TurnFinishRequest{Error: fail}},
		{name: "failed before it streamed", set: func(tr *turn) { tr.setCompaction(nil) }, req: nodebridge.TurnFinishRequest{Error: fail}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr, _, _, _, _ := localFinishTurn(t)
			tr.p.ThreadID, tr.storageID = "th", "th--a"
			tr.p.TurnStartedAtMs = 1767225600000
			tr.p.UIMessagesForCompaction = json.RawMessage(`[{"id":"u1","role":"user"}]`)
			mid := &midTurnCompaction{}
			mid.state.LiveCompaction = live
			tr.setCompaction(mid)
			var got []LiveCompactionWrite
			tr.r.PersistLiveCompaction = func(_ context.Context, w LiveCompactionWrite) bool {
				got = append(got, w)
				return true
			}
			if c.set != nil {
				c.set(tr)
			}
			if _, err := (localBridge{tr}).TurnFinish(context.Background(), c.req); err != nil {
				t.Fatal(err)
			}
			if len(got) != c.want {
				t.Fatalf("written %d times, want %d", len(got), c.want)
			}
			ok := c.req.Outcome != nil && c.req.CapturedError == nil
			if c.want == 1 && (got[0].BubbleID != "th--a" || got[0].OnlyIfLast == ok || got[0].Live.Val("summary") != "S") {
				t.Fatalf("%+v", got[0])
			}
		})
	}
}
