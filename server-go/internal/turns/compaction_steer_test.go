package turns

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// compactingBridge compacts on the first /turn/compact only.
type compactingBridge struct {
	*fakeBridge
	cmu   sync.Mutex
	calls int
}

func (c *compactingBridge) TurnCompact(_ context.Context, req nodebridge.TurnCompactRequest) (*nodebridge.TurnCompactResponse, error) {
	c.cmu.Lock()
	c.calls++
	first := c.calls == 1
	c.cmu.Unlock()
	st := req.State
	if !first {
		return &nodebridge.TurnCompactResponse{Kind: "none", State: st}, nil
	}
	step := float64(req.Input.StepNumber)
	st.LastCompactionStep = &step
	return &nodebridge.TurnCompactResponse{Kind: "compacted", Messages: json.RawMessage(`[{"role":"user","content":"SUMMARY-OF-TURN"}]`), State: st}, nil
}

// TestRunSteeringAfterMidTurnCompaction: a steering message folded in after
// a mid-turn compaction continues from the compacted history the last step
// sent, not the history from before the compaction, which went out again
// and was compacted a second time (Discord: iamguantik).
func TestRunSteeringAfterMidTurnCompaction(t *testing.T) {
	t.Setenv("ALMA_NODE_COMPACT", "1")
	b, th := newFakeBridge(), &fakeThreads{}
	cb := &compactingBridge{fakeBridge: b}
	b.setup = func(r *Runner) { r.Bridge = cb }
	big := `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","usage":{"prompt_tokens":900,"completion_tokens":2,"total_tokens":902}}` + "\n\n"
	l := &llm{script: []func(http.ResponseWriter, http.Flusher){
		sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"text\":\"hi\"}"}}]}`, ""),
			chunk(`{}`, "tool_calls"), big),
		func(w http.ResponseWriter, f http.Flusher) {
			b.mu.Lock()
			b.pending = 1
			b.mu.Unlock()
			sse(chunk(`{"role":"assistant","content":"first"}`, ""), chunk(`{}`, "stop"))(w, f)
		},
		sse(chunk(`{"role":"assistant","content":"second"}`, ""), chunk(`{}`, "stop")),
	}}
	b.steers = `[{"role":"user","content":"also this"}]`
	_, fin := startTurn(t, l, b, th, func(p map[string]any) {
		p["modelMessages"] = []any{map[string]any{"role": "user", "content": "ORIGINAL-HISTORY"}}
		p["autoCompactSettings"] = map[string]any{"enabled": true, "threshold": 80}
		p["contextWindow"] = 1000
		p["hasSummaryModel"] = true
		p["tools"] = []any{map[string]any{"name": "echo", "type": "function", "inputSchema": map[string]any{
			"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}}}
	})
	if fin.Outcome == nil {
		t.Fatalf("finish = %+v", fin)
	}
	if cb.calls == 0 {
		t.Fatal("mid-turn compaction never ran")
	}
	if len(l.bodies) != 3 {
		t.Fatalf("%d requests: %v", len(l.bodies), l.bodies)
	}
	if strings.Contains(l.bodies[1], "ORIGINAL-HISTORY") || !strings.Contains(l.bodies[1], "SUMMARY-OF-TURN") {
		t.Fatalf("step 1 was not compacted: %s", l.bodies[1])
	}
	steered := l.bodies[2]
	if strings.Contains(steered, "ORIGINAL-HISTORY") {
		t.Fatalf("the steered call sent the history from before the compaction again: %s", steered)
	}
	if !strings.Contains(steered, "SUMMARY-OF-TURN") || !strings.Contains(steered, "first") || !strings.Contains(steered, "also this") {
		t.Fatalf("steered call = %s", steered)
	}
}
