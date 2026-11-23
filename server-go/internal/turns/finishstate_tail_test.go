package turns

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// The finish state's systemPrompt is what bt.prepared holds: the prompt
// before Go's tail, until a step request carried the completed prompt and
// Node's bridge took it in.
func TestFinishStateSystemPromptFollowsAdoption(t *testing.T) {
	p := &nodebridge.TurnPrepareResponse{SystemPrompt: "head\n\n## Activity Recorder (enabled)"}
	tr := &turn{p: p, preTailSystemPrompt: "head"}
	if got := tr.finishState().SystemPrompt; got != "head" {
		t.Fatalf("before a step request: %q", got)
	}
	sp := p.SystemPrompt
	c := &midTurnCompaction{systemPrompt: &sp, systemSent: func() { tr.tailAdopted.Store(true) }, bridge: &fakeCompactBridge{answers: []func(nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse{func(nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse {
		return &nodebridge.TurnCompactResponse{Kind: "none"}
	}}}}
	if _, err := c.call(t.Context(), nodebridge.TurnCompactInput{}); err != nil {
		t.Fatal(err)
	}
	if got := tr.finishState().SystemPrompt; got != p.SystemPrompt {
		t.Fatalf("after a step request carried it: %q", got)
	}
}

// G7 part 6: Go's stream clock lands in the finalize window on Node's
// performance clock and in the finish state as Go's (goClock); a begin
// without the window's offset keeps Node's.
func TestStampGenerationRequested(t *testing.T) {
	off, g := 1.7e12, 5.0
	p := &nodebridge.TurnPrepareResponse{GenerationRequestedAtMs: off + g, FinalizeWindow: &nodebridge.TurnFinalizeResponse{PerfOffsetMs: &off, GenerationRequestedAt: &g}}
	orig := p.FinalizeWindow
	now := time.UnixMicro(int64((off + 250.5) * 1000))
	stampGenerationRequested(p, now)
	if !p.GoClock || p.GenerationRequestedAtMs != off+250.5 || *p.FinalizeWindow.GenerationRequestedAt != 250.5 || *orig.GenerationRequestedAt != 5 {
		t.Fatalf("stamped: %+v, window %v", p, *p.FinalizeWindow.GenerationRequestedAt)
	}
	if st := nodebridge.FinishStateFrom(p); !st.GoClock || st.GenerationRequestedAt != off+250.5 {
		t.Fatalf("finish state: %+v", st)
	}
	q := &nodebridge.TurnPrepareResponse{GenerationRequestedAtMs: 7, FinalizeWindow: &nodebridge.TurnFinalizeResponse{}}
	stampGenerationRequested(q, now)
	if q.GoClock || q.GenerationRequestedAtMs != 7 {
		t.Fatalf("no offset: %+v", q)
	}
	if b, _ := json.Marshal(nodebridge.FinishStateFrom(q)); strings.Contains(string(b), "goClock") {
		t.Fatalf("Node's clock sent as Go's: %s", b)
	}
}
