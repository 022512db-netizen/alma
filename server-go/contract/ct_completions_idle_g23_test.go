//go:build contract

package contract

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G23: POST /api/chat/completions on a lazy launch. Node's
// /__alma_go/completions/prepare used to be asked for every request, so
// the first completion woke Node. While Node is idle Go prepares the
// requests that prepare hands over itself (text-only messages, no tools,
// a custom / openai / anthropic provider); the rest still wake Node.
// The same calls before and after the wake must answer alike and send
// the provider the same requests (prompt-cache markers included).
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtCompletionsIdleG23$' sh server-go/scripts/contract.sh go
func TestCtCompletionsIdleG23(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	custom := b23ProviderWith(t, c, llm, "custom", "mock-g23-chat", map[string]any{"apiFormat": "openai-chat"})
	openaiM := b23ProviderWith(t, c, llm, "openai", "mock-g23-openai", nil)
	anthropicM := b23ProviderWith(t, c, llm, "anthropic", "mock-g23-anthropic", nil)
	headers := b23ProviderWith(t, c, llm, "custom", "mock-g23-h", map[string]any{"apiFormat": "openai-chat",
		"customHeaders": `{"X-Ct-G23":"one"}`})

	round := func() []string {
		r := &b23Comp{t: t, c: c, llm: llm}
		llm.SetDefault(mockllm.Reply{Text: "idle or not", ChunkSize: 5, Usage: &mockllm.Usage{Input: 7, Output: 3}})
		for _, m := range []struct{ name, model string }{{"custom", custom}, {"openai", openaiM}, {"anthropic", anthropicM}, {"custom headers", headers}} {
			r.call(m.name+" stream", map[string]any{"model": m.model, "messages": b23History("ct-g23 stream")}, true)
			r.call(m.name+" non-stream", map[string]any{"model": m.model, "stream": false, "messages": b23History("ct-g23 once")}, true)
		}
		r.call("stream null", map[string]any{"model": custom, "stream": nil, "messages": userMsgs("ct-g23 null")}, true)
		r.call("empty tools", map[string]any{"model": anthropicM, "tools": []any{}, "stream": false, "messages": userMsgs("ct-g23 et")}, true)
		r.call("model not enabled", map[string]any{"model": strings.SplitN(custom, ":", 2)[0] + ":mock-g23-other", "stream": false,
			"messages": userMsgs("ct-g23 other")}, true)
		two := append(b23History("ct-g23 two systems"), map[string]any{"id": "s2", "role": "system",
			"parts": []any{map[string]any{"type": "text", "text": "Second."}}})
		r.call("two systems", map[string]any{"model": custom, "stream": false, "messages": two}, true)
		llm.SetDefault(mockllm.Reply{Status: 400, ErrorMessage: "ct-g23 refused"})
		r.call("upstream error", map[string]any{"model": custom, "stream": false, "messages": userMsgs("ct-g23 e")}, true)
		return r.lines
	}
	idle := round()
	if fresh && logPath != "" {
		g21NoNode(t, logPath, "completions")
		b, _ := os.ReadFile(logPath)
		if n := strings.Count(string(b), "[completions-g23] "); n != 13 {
			t.Errorf("prepared in Go while idle %d times, want 13", n)
		}
	}
	ctG22WakeNode(c)
	woken := round()
	if !slices.Equal(idle, woken) {
		t.Fatalf("completions idle vs Node up:\n%s", ctLineDiff(idle, woken))
	}
}

// ctLineDiff shows the first lines two transcripts differ at.
func ctLineDiff(a, b []string) string {
	var out []string
	for i := 0; i < max(len(a), len(b)) && len(out) < 12; i++ {
		var x, y string
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			out = append(out, "- "+x, "+ "+y)
		}
	}
	return strings.Join(out, "\n")
}
