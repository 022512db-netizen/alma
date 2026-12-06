package acp

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

func mustObj(t *testing.T, s string) *jsjson.Object {
	t.Helper()
	var o jsjson.Object
	if err := o.UnmarshalJSON([]byte(s)); err != nil {
		t.Fatal(err)
	}
	return &o
}

func iv(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// Discord: Xmegz — Claude Code turns recorded 0 tokens.
func TestPromptUsage(t *testing.T) {
	u := promptUsage(mustObj(t, `{"stopReason":"end_turn","usage":{"inputTokens":12,"outputTokens":340,"cachedReadTokens":20000,"cachedWriteTokens":1500,"totalTokens":21852}}`))
	if iv(u.InputTokens.Total) != 21512 || iv(u.InputTokens.NoCache) != 12 || iv(u.InputTokens.CacheRead) != 20000 || iv(u.InputTokens.CacheWrite) != 1500 || iv(u.OutputTokens.Total) != 340 || u.OutputTokens.Reasoning != nil {
		t.Fatalf("claude-agent-acp usage: %+v %+v", u.InputTokens, u.OutputTokens)
	}
	u = promptUsage(mustObj(t, `{"usage":{"inputTokens":1000,"outputTokens":50,"cachedReadTokens":800,"totalTokens":1050,"thoughtTokens":20}}`))
	if iv(u.InputTokens.Total) != 1000 || iv(u.InputTokens.NoCache) != 200 || iv(u.OutputTokens.Text) != 30 || iv(u.OutputTokens.Reasoning) != 20 {
		t.Fatalf("cache inside inputTokens: %+v %+v", u.InputTokens, u.OutputTokens)
	}
	for _, s := range []string{`{"stopReason":"end_turn"}`, `{"usage":null}`, `{"usage":{"totalTokens":3}}`} {
		if u := promptUsage(mustObj(t, s)); u.InputTokens.Total != nil || u.OutputTokens.Total != nil {
			t.Fatalf("%s: want empty usage, got %+v", s, u)
		}
	}
	if u := promptUsage(nil); u.InputTokens.Total != nil {
		t.Fatal("nil response")
	}
}
