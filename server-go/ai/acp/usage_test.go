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

// Discord: tangcuyu — agy's PromptResponse sums every request of the turn
// (2,086,358 on a 1,048,576 window): the turn measures the latest used.
func TestWithContextUsed(t *testing.T) {
	sum := promptUsage(mustObj(t, `{"usage":{"inputTokens":2086358,"outputTokens":9000,"cachedReadTokens":1600000,"totalTokens":2095358}}`))
	u := withContextUsed(sum, 174000)
	if iv(u.InputTokens.Total) != 174000 || iv(u.OutputTokens.Total) != 9000 {
		t.Fatalf("scaled: %+v %+v", u.InputTokens, u.OutputTokens)
	}
	if *u.InputTokens.NoCache+*u.InputTokens.CacheRead+*u.InputTokens.CacheWrite != 174000 || *u.InputTokens.CacheRead != 133438 {
		t.Fatalf("cache split: %+v", u.InputTokens)
	}
	if iv(sum.InputTokens.Total) != 2086358 {
		t.Fatalf("the response's usage was changed in place")
	}
	one := promptUsage(mustObj(t, `{"usage":{"inputTokens":80000,"outputTokens":500,"totalTokens":80500}}`))
	if withContextUsed(one, 90000) != one || withContextUsed(one, 0) != one {
		t.Fatal("a one-request turn keeps the response's counts")
	}
	alone := withContextUsed(emptyUsage(), 42000)
	if iv(alone.InputTokens.Total) != 42000 || iv(alone.OutputTokens.Total) != 0 {
		t.Fatalf("used alone: %+v %+v", alone.InputTokens, alone.OutputTokens)
	}
	n := mustObj(t, `{"sessionId":"s","update":{"sessionUpdate":"usage_update","used":174000,"size":1048576}}`)
	if used, ok := contextUsedOf(n); !ok || used != 174000 {
		t.Fatalf("contextUsedOf = %d %v", used, ok)
	}
	if _, ok := contextUsedOf(mustObj(t, `{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk"}}`)); ok {
		t.Fatal("not a usage_update")
	}
}
