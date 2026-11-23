package turns

import (
	"testing"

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
