package turns

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// toolHeavyThread mirrors context-compactor.test.ts's: each turn a short ask,
// then an agent row with three ~10k-token tool outputs.
func toolHeavyThread(t *testing.T, turns int) ([]any, []int) {
	t.Helper()
	var rows []map[string]any
	for n := 0; n < turns; n++ {
		var parts []any
		for k := 0; k < 3; k++ {
			parts = append(parts, map[string]any{"type": "step-start"}, map[string]any{
				"type": "tool-Bash", "toolCallId": fmt.Sprintf("t%dc%d", n, k), "state": "output-available",
				"input": map[string]any{"command": "cat"}, "output": strings.Repeat(string(rune('a'+k)), 40_000),
			})
		}
		parts = append(parts, map[string]any{"type": "text", "text": fmt.Sprintf("done %d", n)})
		rows = append(rows,
			map[string]any{"id": fmt.Sprintf("u%d", n), "role": "user", "parts": []any{map[string]any{"type": "text", "text": fmt.Sprintf("ask %d", n)}}},
			map[string]any{"id": fmt.Sprintf("a%d", n), "role": "assistant", "parts": parts})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	msgs := v.([]any)
	tokens := make([]int, len(msgs))
	for i, m := range msgs {
		if tokens[i], err = estimateUIMessageTokens(m); err != nil {
			t.Fatal(err)
		}
	}
	return msgs, tokens
}

func TestClearingAwareKeepIndexKeepsRecentTurns(t *testing.T) {
	msgs, tokens := toolHeavyThread(t, 6)
	const target = 100_000
	byTurns, _ := keepIndexByTurns(msgs, 4)
	raw, err := budgetAwareKeepIndex(msgs, 4, target, tokens)
	if err != nil || raw <= byTurns {
		t.Fatalf("raw keep %d (err %v), want past the turn boundary %d", raw, err, byTurns)
	}
	got, cleared, err := clearingAwareKeepIndex(msgs, 4, target, tokens, estimateUIMessageTokens, uiToolOutputClearer(true, target))
	if err != nil || got != byTurns || !cleared {
		t.Fatalf("clearing-aware keep = %d, %v, %v; want %d, true", got, cleared, err, byTurns)
	}
	// No archive, no clearing: the raw boundary.
	if got, cleared, _ := clearingAwareKeepIndex(msgs, 4, target, tokens, estimateUIMessageTokens, nil); got != raw || cleared {
		t.Fatalf("without clearing = %d, %v; want %d, false", got, cleared, raw)
	}
	// Nothing dropped by the budget: the turn boundary, untouched.
	if got, cleared, _ := clearingAwareKeepIndex(msgs, 4, 1_000_000, tokens, estimateUIMessageTokens, uiToolOutputClearer(true, 1_000_000)); got != byTurns || cleared {
		t.Fatalf("roomy target = %d, %v; want %d, false", got, cleared, byTurns)
	}
}
