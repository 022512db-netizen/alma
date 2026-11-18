//go:build contract

package contract

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestB5CustomHeadersTurn: turns on custom providers whose customHeaders
// are not a plain object of ASCII strings. getAIModel passes the parsed
// JSON as the SDK's headers; withUserAgentSuffix spreads it, drops nulls
// and __proto__, lowercases the names and builds a fetch Headers — String()
// of every value (1.5, true, [object Object], "1,,x,2,3"), the values
// trimmed, sent as latin1 bytes. A top-level array or string spreads into
// index names. A name that is not a token, a value with NUL/CR/LF, or a
// character above U+00FF is a TypeError before any request.
// useMaxCompletionTokens spreads the raw values over the SDK's record again
// when the body has max_tokens (null becomes "null", a mixed-case name is
// sent twice). Go builds the
// same headers (turns.sdkHeaders / spreadHeaders) and fails with the same
// TypeErrors.
//
// With ALMA_GO_TURNS=1 the go modes stream these turns in Go
// (b5:custom-headers-shape now only keeps shapes Go cannot send the same
// way); ALMA_NODE_CUSTOM_HEADERS=1 keeps every non-plain shape in Node. The
// golden is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestB5CustomHeadersTurn sh scripts/contract.sh node
//	CT_RUN=TestB5CustomHeadersTurn sh scripts/contract.sh go
//	ALMA_NODE_CUSTOM_HEADERS=1 CT_RUN=TestB5CustomHeadersTurn sh scripts/contract.sh go
func TestB5CustomHeadersTurn(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	var lines []string
	kinds := map[string]mockllm.Kind{"openai-chat": mockllm.KindChat, "anthropic": mockllm.KindAnthropic, "openai-responses": mockllm.KindResponses}
	mixed := `{"X-Ct-Num":1.5,"x-ct-bool":true,"x-ct-null":null,"x-ct-obj":{"a":1},"x-ct-arr":[1,null,"x",[2,3]],` +
		`"x-ct-big":1e21,"x-ct-neg":-0,"x-ct-latin":"café ÿ","x-ct-trim":"  v \t","x-ct-nbsp":" "}`
	legs := []struct {
		label, format, headers string
		mct                    bool
	}{
		{"mixed", "openai-chat", mixed, false},
		{"mixed mct", "openai-chat", mixed, true},
		{"array", "openai-chat", `[["x","y"],"z",null]`, false},
		{"string", "openai-chat", `"ab"`, false},
		{"proto", "openai-chat", `{"__proto__":"x","x-ct-a":"1"}`, false},
		{"number", "openai-chat", `1`, false},
		{"bad name", "openai-chat", `{"x-ct-a":"1","X Y":"1"}`, false},
		{"empty name", "openai-chat", `{"":"1"}`, false},
		{"lf value", "openai-chat", `{"x-ct-a":"x\ny"}`, false},
		{"nul value", "openai-chat", `{"x-ct-a":"  x\u0000y \n"}`, false},
		{"wide value", "openai-chat", `{"x-ct-ok":"1","x-ct-a":"ab中"}`, false},
		{"wide name", "openai-chat", `{"b c":"x","x-ct-a":"😀"}`, false},
		{"wide value mct", "openai-chat", `{"x-ct-a":"ab中"}`, true},
		{"mixed", "anthropic", mixed, false},
		{"bad name", "anthropic", `{"X Y":"1"}`, false},
		{"mixed", "openai-responses", mixed, false},
		{"wide value", "openai-responses", `{"x-ct-a":"中"}`, false},
	}
	for _, leg := range legs {
		label := leg.format + " " + leg.label
		tag := "ct-b5-hdrs [" + label + "]"
		llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "ok " + label})
		extra := map[string]any{"apiFormat": leg.format, "customHeaders": leg.headers}
		caps := map[string]any{"functionCalling": true}
		if leg.mct {
			// The customFetch spreads the headers only over a body with max_tokens.
			extra["useMaxCompletionTokens"] = true
			caps["maxOutputTokens"] = 777
		}
		model := b5Provider(t, c, llm, "custom", extra, map[string]any{"capabilityOverrides": caps})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, tag), tid)
		if i := indexOf(evs, 0, isType("generation_error")); i >= 0 {
			lines = append(lines, label+" generation_error error="+string(mustJSON(dig(evs[i], "data", "error")))+
				" details="+string(mustJSON(dig(evs[i], "data", "details"))))
		} else if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not end; types %v", label, evTypes(evs))
		}
		var sent []mockllm.Request
		for _, r := range llm.RequestsOf(kinds[leg.format]) {
			if r.Stream && strings.Contains(r.LastUserText(), tag) {
				sent = append(sent, r)
			}
		}
		lines = append(lines, fmt.Sprintf("%s requests=%d", label, len(sent)))
		if len(sent) == 0 {
			continue
		}
		var hs []string
		for name, vs := range sent[0].Header {
			n := strings.ToLower(name)
			if !strings.HasPrefix(n, "x-ct") && strings.Trim(n, "0123456789") != "" && n != "__proto__" {
				continue
			}
			hs = append(hs, fmt.Sprintf("%s=%q", n, strings.Join(vs, " | ")))
		}
		sort.Strings(hs)
		lines = append(lines, label+" headers "+strings.Join(hs, " "))
		if leg.mct {
			lines = append(lines, fmt.Sprintf("%s max_tokens=%v max_completion_tokens=%v", label, sent[0].JSON["max_tokens"], sent[0].JSON["max_completion_tokens"]))
		}
		lines = append(lines, label+" text="+string(mustJSON(lastAssistantText(t, c, tid))))
	}
	goldenCompare(t, "b5-custom-headers-turn.golden.txt", lines)
}

func lastAssistantText(t *testing.T, c *ctClient, tid string) string {
	t.Helper()
	ids, rows := tfRows(t, c, tid)
	for i := len(ids) - 1; i >= 0; i-- {
		if str(dig(rows[ids[i]], "message", "role")) == "assistant" {
			return assistantText(rows[ids[i]])
		}
	}
	return ""
}
