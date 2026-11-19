//go:build contract

package contract

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnaimodel): a Go-driven turn's model is resolved in Go only
// (turns/aimodel.go in go mode; prepareTurnRequest's getAIModel in node
// mode). What prepare derived from the model is the mid-turn compaction
// estimate's wire-safe flag (sendsNativeToolResultImages): an
// OpenAI-compatible provider (moonshot) prices a tool result's inline PDF at
// one token per base64 char, a native one (anthropic) does not. Each leg
// seeds five turns, then a step calls the MCP fixture's aimodel_pdf (48000
// base64 chars) and reports 140000 input tokens of a 200000 window (trigger
// 160000): moonshot compacts, anthropic does not. The golden is that verdict
// per leg.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnAIModel sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnAIModel sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_AI_MODEL=1 CT_RUN=TestTurnAIModel sh server-go/scripts/contract.sh go
func TestTurnAIModel(t *testing.T) {
	// Only go mode makes turns Go-driven (go-proxy streams them in Node).
	inGo := os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_NODE_TURN_AI_MODEL") != "1"
	resolved := func() int { return strings.Count(b24Log(t), "[turnaimodel] resolved the turn's model in Go") }
	c := newClient(t)
	llm := ctLLM(t)
	node, script := ctMCPScript(t)
	server := uniq("ct-aim")
	c.post("/api/mcp-servers", map[string]any{
		"name":   server,
		"config": map[string]any{"command": node, "args": []string{script, server, "aimodel"}},
	}).Want(201)
	t.Cleanup(func() { ctMCPRemove(t, c, server) })
	ctMCPWaitConnected(t, c, server)
	tool := server + "__aimodel_pdf"

	isSummary := func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(r.LastUserText(), "full conversation to compact")
	}
	llm.On(isSummary, mockllm.Reply{Text: "ct-aim-summary"})

	var lines []string
	for _, leg := range []struct {
		label, typ string
	}{{"moonshot", "moonshot"}, {"anthropic", "anthropic"}} {
		var model string
		if leg.typ == "moonshot" {
			model = b6Provider(t, c, "moonshot", llm.URL+"/v1", "mock-aim", nil)
		} else {
			model = b5Provider(t, c, llm, leg.typ, nil, nil)
		}
		b6WindowModel(t, c, model, 200000)
		tag := uniq("ct-aim-" + leg.label)
		callID := "call_ct_aim_" + leg.label
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		for i := 0; i < 5; i++ {
			evs := turnEvents(t, ws, generate(t, ws, tid, model, fmt.Sprintf("%s seed-%d hello", tag, i)), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("%s: seed %d did not complete; types %v", leg.label, i, evTypes(evs))
			}
		}
		llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(callID) }, mockllm.Reply{Text: tag + " done"})
		llm.Once(func(r *mockllm.Request) bool {
			return r.Stream && strings.Contains(r.LastUserText(), tag+" go") && !r.HasToolResult(callID)
		}, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: callID, Name: tool, Args: `{}`}},
			Usage:     &mockllm.Usage{Input: 140000, Output: 20},
		})

		before := resolved()
		mark := ws.mark()
		ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{server}, "tools": []string{tool},
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": tag + " go"}}},
		}})
		evs := turnEvents(t, ws, mark, tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", leg.label, evTypes(evs))
		}
		if got := resolved() - before; inGo && got == 0 {
			t.Fatalf("%s: Go did not resolve the model (no [turnaimodel] line)", leg.label)
		} else if !inGo && got != 0 {
			t.Fatalf("%s: Go resolved the model", leg.label)
		}
		var follow bool
		for _, r := range llm.Requests() {
			if r.Stream && r.HasToolResult(callID) && !isSummary(&r) {
				follow = true
			}
		}
		if !follow {
			t.Fatalf("%s: no follow-up step after the tool", leg.label)
		}
		compacted := "no"
		if done := indexOf(evs, 0, isType("context_compacted")); done >= 0 {
			compacted = fmt.Sprintf("success=%v duringMultiTurn=%v count=%v",
				dig(evs[done], "data", "success"), dig(evs[done], "data", "duringMultiTurn"), dig(evs[done], "data", "compactedMessageCount"))
		}
		lines = append(lines, fmt.Sprintf("%s compacted=%s", leg.label, compacted))
	}
	goldenCompare(t, "turn-aimodel.golden.txt", lines)
}
