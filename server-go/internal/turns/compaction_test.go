package turns

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type fakeCompactBridge struct {
	Bridge
	reqs    []nodebridge.TurnCompactRequest
	answers []func(nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse
}

func (f *fakeCompactBridge) TurnCompact(_ context.Context, req nodebridge.TurnCompactRequest) (*nodebridge.TurnCompactResponse, error) {
	f.reqs = append(f.reqs, req)
	a := f.answers[0]
	f.answers = f.answers[1:]
	return a(req), nil
}

func compactPrepared(mut func(*nodebridge.TurnPrepareResponse)) *nodebridge.TurnPrepareResponse {
	cw := 1000.0
	p := &nodebridge.TurnPrepareResponse{TurnID: "t1", AutoCompactSettings: json.RawMessage(`{"enabled":true,"threshold":80}`), ContextWindow: &cw, HasSummaryModel: true}
	if mut != nil {
		mut(p)
	}
	return p
}

func TestMidTurnCompactionGate(t *testing.T) {
	f := &fakeCompactBridge{}
	for name, mut := range map[string]func(*nodebridge.TurnPrepareResponse){
		"auto-compact off": func(p *nodebridge.TurnPrepareResponse) { p.AutoCompactSettings = json.RawMessage(`{"enabled":false}`) },
		"no window":        func(p *nodebridge.TurnPrepareResponse) { p.ContextWindow = nil },
		"no summary model": func(p *nodebridge.TurnPrepareResponse) { p.HasSummaryModel = false },
		"native context":   func(p *nodebridge.TurnPrepareResponse) { p.UsesNativeContextManagement = true },
	} {
		if newMidTurnCompaction(f, compactPrepared(mut)).due(1) {
			t.Fatalf("%s: compaction must not run", name)
		}
	}
	c := newMidTurnCompaction(f, compactPrepared(nil))
	c.startCall()
	if c.due(0) || !c.due(1) {
		t.Fatal("step 0 is checked before streamText; step 1 is due")
	}
	last := 3.0
	c.state.LastCompactionStep = &last
	if c.due(4) || !c.due(5) {
		t.Fatal("compactions are spaced 2 steps apart")
	}
	// A bridge without /turn/compact (tests' fakes) never compacts.
	if newMidTurnCompaction(nil, compactPrepared(nil)).due(1) {
		t.Fatal("no compact bridge")
	}
}

// Usage known: the first ask carries no messages; Node's need-messages
// brings a quiet second ask with them; a compaction's state comes back.
func TestMidTurnCompactionTwoPhase(t *testing.T) {
	f := &fakeCompactBridge{}
	live := json.RawMessage(`{"summary":"s","keepFromStep":2}`)
	f.answers = []func(nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse{
		func(r nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse {
			return &nodebridge.TurnCompactResponse{Kind: "need-messages", State: r.State}
		},
		func(r nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse {
			st := r.State
			two := 2.0
			st.LastCompactionStep, st.AllowOneExtraStep, st.RewroteModelList, st.LiveCompaction = &two, true, true, live
			return &nodebridge.TurnCompactResponse{Kind: "compacted", Messages: json.RawMessage(`[{"role":"user","content":"summary"}]`), StaleSignatures: []string{"sig"}, State: st}
		},
	}
	c := newMidTurnCompaction(f, compactPrepared(nil))
	c.startCall()
	in := 900
	steps := []*ai.StepResult{{}, {Usage: ai.Usage{InputTokens: &in}}}
	steps[1].Response.Messages = []ai.ModelMessage{
		{Role: "assistant", Parts: []ai.ModelPart{{Type: "text", Text: "a"}}},
		{Role: "tool", Parts: []ai.ModelPart{{Type: "tool-result", ToolCallID: "c1", ToolName: "Bash"}}},
	}
	msgs := []ai.ModelMessage{{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "hi"}}}}
	beats := 0
	out, stale := c.step(context.Background(), ai.PrepareStepOptions{StepNumber: 2, Steps: steps}, msgs, []string{"Bash"}, func() { beats++ })
	if len(f.reqs) != 2 {
		t.Fatalf("%d asks", len(f.reqs))
	}
	first, _ := json.Marshal(f.reqs[0])
	second, _ := json.Marshal(f.reqs[1])
	if strings.Contains(string(first), `"messages"`) || !strings.Contains(string(first), `"lastCompactionStep":null`) || !strings.Contains(string(first), `"inputTokens":900`) {
		t.Fatalf("first ask: %s", first)
	}
	if !strings.Contains(string(first), `"lastStepToolMessages":[{"role":"tool"`) || strings.Count(string(first), `"role":"assistant"`) != 0 {
		t.Fatalf("first ask tool messages: %s", first)
	}
	if !strings.Contains(string(second), `"messages":[{"role":"user"`) || !strings.Contains(string(second), `"quiet":true`) {
		t.Fatalf("second ask: %s", second)
	}
	if f.reqs[0].Input.StepCount != 2 || f.reqs[0].State.StreamCallIndex != 0 {
		t.Fatalf("input %+v state %+v", f.reqs[0].Input, f.reqs[0].State)
	}
	if len(out) != 1 || out[0].Role != "user" || len(stale) != 1 || stale[0] != "sig" {
		t.Fatalf("compacted %v stale %v", out, stale)
	}
	if c.extraStep() != 1 || string(c.liveCompaction()) != string(live) || c.due(3) || !c.due(4) {
		t.Fatal("state not taken from Node")
	}
	// The next streamText call resets the spacing and the extra step, and
	// counts the previous call's steps.
	c.endCall(make([]*ai.StepResult, 5))
	c.startCall()
	if c.extraStep() != 0 || !c.due(1) || c.state.TurnStepsBeforeThisCall != 5 || c.state.StreamCallIndex != 1 || !c.state.RewroteModelList {
		t.Fatalf("per-call reset: %+v", c.state)
	}
	c.endCall(nil) // no steps: stepsInPreviousCall stays 0
	c.startCall()
	if c.state.TurnStepsBeforeThisCall != 5 {
		t.Fatalf("empty call counted: %+v", c.state)
	}
}

// Step 0 of a continuation call (auto-continue, steering, the Gemini retry)
// re-sends the previous call's last step plus its tool results: it is
// checked, anchored on that step's usage. A 353k request on a 272k window
// went out unchecked this way.
func TestMidTurnCompactionContinuationStepZero(t *testing.T) {
	f := &fakeCompactBridge{}
	f.answers = []func(nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse{
		func(r nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse {
			return &nodebridge.TurnCompactResponse{Kind: "need-messages", State: r.State}
		},
		func(r nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse {
			st := r.State
			zero := 0.0
			st.LastCompactionStep = &zero
			return &nodebridge.TurnCompactResponse{Kind: "compacted", Messages: json.RawMessage(`[{"role":"user","content":"summary"}]`), State: st}
		},
	}
	c := newMidTurnCompaction(f, compactPrepared(nil))
	c.startCall()
	if c.due(0) {
		t.Fatal("the first call's step 0 is the turn-start decision's")
	}
	// A call that ran no step leaves nothing to anchor on.
	c.endCall(nil)
	c.startCall()
	if c.due(0) {
		t.Fatal("no previous step: step 0 has no anchor")
	}
	in := 900
	last := &ai.StepResult{Usage: ai.Usage{InputTokens: &in}}
	last.Response.Messages = []ai.ModelMessage{
		{Role: "assistant", Parts: []ai.ModelPart{{Type: "tool-call", ToolCallID: "c1", ToolName: "Read"}}},
		{Role: "tool", Parts: []ai.ModelPart{{Type: "tool-result", ToolCallID: "c1", ToolName: "Read"}}},
	}
	c.endCall([]*ai.StepResult{{}, {}, last})
	c.startCall()
	if !c.due(0) {
		t.Fatal("a continuation call's step 0 is due")
	}
	msgs := []ai.ModelMessage{{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "continue"}}}}
	out, _ := c.step(context.Background(), ai.PrepareStepOptions{StepNumber: 0}, msgs, []string{"Read"}, func() {})
	if len(f.reqs) != 2 {
		t.Fatalf("%d asks", len(f.reqs))
	}
	first, _ := json.Marshal(f.reqs[0])
	if !strings.Contains(string(first), `"inputTokens":900`) || !strings.Contains(string(first), `"lastStepToolMessages":[{"role":"tool"`) {
		t.Fatalf("step 0 is anchored on the previous call's last step: %s", first)
	}
	if r := f.reqs[0]; r.Input.StepNumber != 0 || r.Input.StepCount != 0 || r.State.StreamCallIndex != 2 || r.State.TurnStepsBeforeThisCall != 3 {
		t.Fatalf("input %+v state %+v", r.Input, r.State)
	}
	if len(out) != 1 || out[0].Role != "user" {
		t.Fatalf("compacted %v", out)
	}
	if c.due(1) || !c.due(2) {
		t.Fatal("a step-0 compaction spaces the next one")
	}
}

// Without usage (or zero input tokens) the messages go in the first ask.
func TestMidTurnCompactionNoUsage(t *testing.T) {
	f := &fakeCompactBridge{}
	f.answers = []func(nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse{
		func(r nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse {
			return &nodebridge.TurnCompactResponse{Kind: "none", State: r.State}
		},
	}
	c := newMidTurnCompaction(f, compactPrepared(nil))
	c.startCall()
	msgs := []ai.ModelMessage{{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "hi"}}}}
	out, _ := c.step(context.Background(), ai.PrepareStepOptions{StepNumber: 1, Steps: []*ai.StepResult{{}}}, msgs, nil, func() {})
	if out != nil || len(f.reqs) != 1 || f.reqs[0].Input.Messages == nil || f.reqs[0].Input.Quiet {
		t.Fatalf("asks %+v", f.reqs)
	}
}
