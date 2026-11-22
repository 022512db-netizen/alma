package turns

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G4c: with a Go rememberer, a widened tool set is remembered in Go and
// Node is not asked; a rememberer that fails leaves the quiet ask to Node.
func TestMidTurnCompactionRemembersInGo(t *testing.T) {
	f := &fakeCompactBridge{}
	ol := 8000.0
	cw := 200_000.0
	bashJSON := `{"description":"run"}`
	grepJSON := `{"description":"grep files"}`
	tools := [][]any{toolStat("Bash", bashJSON), toolStat("Grep", grepJSON)}
	remembered := 50 + float64(estimateTextTokens(`{"Bash":`+bashJSON+`}`))
	p := compactPrepared(func(p *nodebridge.TurnPrepareResponse) {
		p.ContextWindow, p.CompactOutputLimit = &cw, &ol
		p.CompactOverhead = &nodebridge.CompactOverhead{SystemPromptTokens: 50, Remembered: &remembered, Tools: &tools}
	})
	c := newMidTurnCompaction(f, p)
	var got []float64
	ok := true
	c.remember = func(_ context.Context, tokens float64) bool { got = append(got, tokens); return ok }
	c.startCall()
	msgs := []ai.ModelMessage{{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "hi"}}}}
	stepAt := func(n int, active []string) {
		steps := make([]*ai.StepResult, n)
		for i := range steps {
			steps[i] = &ai.StepResult{Usage: usageOf(1000, 10, 0)}
		}
		c.step(context.Background(), ai.PrepareStepOptions{StepNumber: n, Steps: steps}, msgs, active, func() {})
	}
	stepAt(1, []string{"Bash"})
	stepAt(3, []string{"Bash", "Grep"})
	stepAt(5, []string{"Grep", "Bash"})
	want := c.overhead.tokens([]string{"Bash", "Grep"})
	if len(f.reqs) != 0 || len(got) != 1 || got[0] != want {
		t.Fatalf("asks %d, remembered %v (want [%v])", len(f.reqs), got, want)
	}
	// It fails: Node's quiet ask remembers it.
	ok = false
	f.answers = append(f.answers, func(r nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse {
		return &nodebridge.TurnCompactResponse{Kind: "none", State: r.State}
	})
	stepAt(7, []string{"Bash"})
	if len(f.reqs) != 1 || !f.reqs[0].Input.RememberOverhead || len(got) != 2 {
		t.Fatalf("asks %+v, remembered %v", f.reqs, got)
	}
}
