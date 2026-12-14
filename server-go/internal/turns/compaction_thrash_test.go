package turns

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// Single-flight compaction lock: concurrent callers on the same thread wait
// for the in-flight compaction instead of running duplicate compactions or
// reading stale uncompacted history (Discord: iamguantik).
func TestThreadCompactionSingleFlight(t *testing.T) {
	const tid = "th-singleflight-test"
	rel1, waited1, err := AcquireThreadCompaction(context.Background(), tid)
	if err != nil || waited1 {
		t.Fatalf("first acquire: waited=%v err=%v", waited1, err)
	}

	// TryAcquire reports busy and provides a waiter channel.
	if _, waiter, ok := TryAcquireThreadCompaction(tid); ok || waiter == nil {
		t.Fatalf("expected TryAcquire to see busy compaction")
	}

	// Second acquire blocks until first releases, and reports waited=true.
	done := make(chan bool, 1)
	go func() {
		rel2, waited2, err := AcquireThreadCompaction(context.Background(), tid)
		if err != nil {
			t.Errorf("second acquire failed: %v", err)
			done <- false
			return
		}
		rel2()
		done <- waited2
	}()

	select {
	case <-done:
		t.Fatal("second acquire returned before first released")
	case <-time.After(30 * time.Millisecond):
	}

	rel1()

	select {
	case waited2 := <-done:
		if !waited2 {
			t.Fatal("expected second acquire to report waited=true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second acquire did not unblock after first released")
	}

	// Context cancellation unblocks waiting caller cleanly.
	rel3, _, err := AcquireThreadCompaction(context.Background(), tid)
	if err != nil {
		t.Fatal(err)
	}
	defer rel3()
	cctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, waited, err := AcquireThreadCompaction(cctx, tid); err == nil || !waited {
		t.Fatalf("expected deadline error with waited=true, got waited=%v err=%v", waited, err)
	}
}

// Mid-turn convergence breaker: when real provider usage after a mid-turn
// compaction is still >= trigger, suspend mid-turn auto-compaction instead of
// looping every 2 steps and invalidating the prompt cache (Discord: iamguantik).
func TestMidTurnCompactionConvergenceCircuitBreaker(t *testing.T) {
	turnprep.ForgetWireStates()
	defer turnprep.ForgetWireStates()

	const tid = "th-midturn-breaker"
	cw := 1_000_000.0
	gate := newCompactGate(json.RawMessage(`{"enabled":true,"threshold":70}`), &cw, nil, false)
	if gate == nil {
		t.Fatal("nil gate")
	}
	last := 1.0
	bridgeCalls := 0
	c := &midTurnCompaction{
		turnID:   "turn-breaker",
		enabled:  true,
		gate:     gate,
		overhead: &overheadModel{systemTokens: 1000},
		apply:    &compactApply{threadID: tid},
		bridge: &fakeCompactBridge{answers: []func(nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse{
			func(nodebridge.TurnCompactRequest) *nodebridge.TurnCompactResponse {
				bridgeCalls++
				return &nodebridge.TurnCompactResponse{Kind: "none"}
			},
		}},
		state: nodebridge.TurnCompactState{
			LastCompactionStep:    &last,
			VerifyAfterCompaction: true,
		},
	}

	// Step 3 (past 2-step spacing) receives real provider usage of 765k >= 700k trigger.
	inTok := 765_000
	outTok := 1_000
	out, _ := c.step(context.Background(), ai.PrepareStepOptions{
		StepNumber: 3,
		Steps:      []*ai.StepResult{{Usage: ai.Usage{InputTokens: &inTok, OutputTokens: &outTok}}},
	}, []ai.ModelMessage{{Role: "user", Content: "hi"}}, nil, func() {})
	if out != nil {
		t.Fatalf("expected breaker to skip compaction, got %d messages", len(out))
	}
	if bridgeCalls != 0 {
		t.Fatalf("expected zero bridge calls after breaker tripped, got %d", bridgeCalls)
	}
	if !c.state.Suspended || c.state.VerifyAfterCompaction {
		t.Fatalf("expected Suspended=true, VerifyAfterCompaction=false; got %+v", c.state)
	}
	if c.due(5) {
		t.Fatal("expected due(5) to be false once suspended")
	}
	if got := turnprep.ThrashFor(tid); got != "suspended" {
		t.Fatalf("expected thread thrash state suspended, got %v", got)
	}
}

// Cross-model family switch (e.g. Gemini 510k -> Claude Opus ~750k heuristic on
// 1M window, 70% threshold): pre-send does not trust Gemini's smaller token
// count or inherit its wireRatio, and triggers a single clean compaction before
// sending an oversized uncompacted request (Discord: iamguantik).
func TestDecideTurnStartCrossModelFamilySwitch(t *testing.T) {
	if !turnprep.CrossModelFamily("google:gemini-2.5-pro", "anthropic:claude-opus-4-6") {
		t.Fatal("expected Gemini -> Claude to be cross-model family")
	}
	if turnprep.CrossModelFamily("anthropic:claude-sonnet-4-5", "anthropic:claude-opus-4-6") {
		t.Fatal("expected Claude -> Claude to stay same family")
	}

	// Build a conversation whose heuristic estimate is ~750k tokens (CJK/logs),
	// while Gemini's stored usage was only 510k (51% < 70%).
	bigCJK := strings.Repeat("日志记录检查上下文压缩", 136_000) // ~1.5M CJK chars -> ~750k heuristic tokens
	raw := `{
		"threadId": "th-cross-model",
		"rows": [
			{"id": "th--u1", "uiId": "u1", "role": "user", "metadata": {}},
			{"id": "th--a1", "uiId": "a1", "role": "assistant", "metadata": {"usage": {"inputTokens": 500000, "outputTokens": 10000}}},
			{"id": "th--u2", "uiId": "u2", "role": "user", "metadata": {}}
		],
		"messages": [
			{"id": "u1", "role": "user", "parts": [{"type": "text", "text": "` + bigCJK + `"}]},
			{"id": "a1", "role": "assistant", "parts": [{"type": "text", "text": "ok"}]},
			{"id": "u2", "role": "user", "parts": [{"type": "text", "text": "继续"}]}
		],
		"systemPrompt": "You are helpful.",
		"toolDefinitionTokens": 5000,
		"fixedOverheadTokens": 5010,
		"contextWindow": 1000000,
		"threshold": 70,
		"configuredKeepRecentMessages": 1,
		"wireRatio": 0.68,
		"thrash": null,
		"crossModelFamily": true
	}`
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	in, _ := jsonx.AsObject(v)
	d, err := DecideTurnStartCompaction(in)
	if err != nil {
		t.Fatal(err)
	}
	if !d.ShouldCompact {
		t.Fatalf("expected cross-model Gemini->Claude switch to trigger pre-send compact, got %+v", d)
	}
	if d.WireRatio != 1 || d.RememberWireRatio {
		t.Fatalf("expected wireRatio reset to 1 without remembering old ratio, got ratio=%v remember=%v", d.WireRatio, d.RememberWireRatio)
	}
}
