package turns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/compaction"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// subagentTurns is n user/assistant turns of about 500 estimated tokens each.
func subagentTurns(n int) []ai.ModelMessage {
	var out []ai.ModelMessage
	for i := 0; i < n; i++ {
		out = append(out, ai.UserMessage("look at part "+strings.Repeat("u", 2000)), ai.AssistantMessage("found "+strings.Repeat("a", 2000)))
	}
	return out
}

func firstContent(t *testing.T, msgs []any) string {
	t.Helper()
	o, _ := jsonx.AsObject(msgs[0])
	s, _ := o.Val("content").(string)
	return s
}

func TestCompactSubagentMessages(t *testing.T) {
	target := compactionTargetTokenLimit(8000, 100, 1)
	calls := 0
	var got compaction.Request
	ok := func(_ context.Context, req compaction.Request) (string, error) {
		calls++
		got = req
		return "## Goal\nfinish the task", nil
	}
	var stages []string
	progress := func(stage, msg string) { stages = append(stages, stage) }
	msgs := subagentTurns(8)
	res, err := compactSubagentMessages(context.Background(), msgs, target, 2, ok, progress)
	if err != nil || res == nil {
		t.Fatalf("compact: %v %v", res, err)
	}
	if calls != 1 || !strings.Contains(got.Transcript+got.Prompt, "look at part") {
		t.Errorf("summary calls %d, request %+v", calls, got)
	}
	if s := firstContent(t, res.messages); !strings.HasPrefix(s, "<context_summary>\n") || !strings.Contains(s, "finish the task") {
		t.Errorf("summary message %q", s)
	}
	if res.compactedCount <= 0 || res.compactedCount >= len(msgs) || res.compact >= res.originalTokens {
		t.Errorf("counts %d of %d, %d -> %d", res.compactedCount, len(msgs), res.originalTokens, res.compact)
	}
	if strings.Join(stages, ",") != "preparing,completed" {
		t.Errorf("stages %v", stages)
	}

	// The summarizer fails: the fallback notice, still smaller.
	fail := func(context.Context, compaction.Request) (string, error) { return "", errors.New("boom") }
	res, err = compactSubagentMessages(context.Background(), msgs, target, 2, fail, func(string, string) {})
	if err != nil || res == nil || !strings.Contains(firstContent(t, res.messages), compactionFallbackSummary) {
		t.Fatalf("fallback: %v %v", res, err)
	}
	// An empty summary is a failure too.
	empty := func(context.Context, compaction.Request) (string, error) { return " ", nil }
	if res, _ = compactSubagentMessages(context.Background(), msgs, target, 2, empty, func(string, string) {}); res == nil || !strings.Contains(firstContent(t, res.messages), compactionFallbackSummary) {
		t.Errorf("empty summary: %v", res)
	}

	// Nothing older than the kept turns.
	if res, err = compactSubagentMessages(context.Background(), subagentTurns(1), target, 2, ok, func(string, string) {}); res != nil || err != nil {
		t.Errorf("one turn: %v %v", res, err)
	}
}

func TestCompactSubagentMessagesTrimsOversizedCheckpoint(t *testing.T) {
	target := compactionTargetTokenLimit(12_000, 100, 1)
	var topics []string
	for i := range 40 {
		topics = append(topics, fmt.Sprintf("### Topic %d\n- Background %d: %s", i, i, strings.Repeat("verbose subagent log ", 35)))
	}
	bloated := strings.Join([]string{
		"## Active work",
		`- **Original request:** "audit compaction"`,
		"- **Done:** initial scan",
		"- **In progress:** validating `feat/subagent-budget`",
		"- **Not done (priority order):**",
		"  1. P0 finish tests",
		"- **Promised, not yet delivered:** None",
		"- **Waiting on:** None",
		"- **First next action:** `go test ./internal/turns`",
		"- **Hard facts (verbatim):**",
		"  - Branch: `feat/subagent-budget`",
		"",
		"## Constraints",
		`- "保留关键分支名和约束"`,
		"",
		"## Decisions",
		"- Keep summary compact — avoid truncation",
		"",
		"## Context",
		strings.Join(topics, "\n\n"),
	}, "\n")

	msgs := subagentTurns(8)
	res, err := compactSubagentMessages(context.Background(), msgs, target, 2, func(context.Context, compaction.Request) (string, error) {
		return bloated, nil
	}, func(string, string) {})
	if err != nil || res == nil {
		t.Fatalf("compact: %v %v", res, err)
	}
	if res.compact >= res.originalTokens {
		t.Fatalf("expected compacted tokens < original: %d >= %d", res.compact, res.originalTokens)
	}
	summaryMsg := firstContent(t, res.messages)
	if !strings.Contains(summaryMsg, "feat/subagent-budget") || !strings.Contains(summaryMsg, `"保留关键分支名和约束"`) {
		t.Fatalf("summary lost Active work or Constraints:\n%s", summaryMsg)
	}
	if strings.Contains(summaryMsg, "### Topic 0") {
		t.Fatalf("expected oldest Context topic to be trimmed")
	}
}

func TestLocalTaskCompactCall(t *testing.T) {
	tr, _, _, _, _ := localTaskTurn(t)
	calls := 0
	tr.r.SubagentSummarize = func(context.Context, compaction.Request) (string, error) {
		calls++
		return "## Goal\nfinish the task", nil
	}
	b := localTaskSide{tr}
	pushLocal(t, b, "t1", `{"type":"setup","toolCallId":"call1","subagentMessageId":"subagent-t1-5","request":{"runId":"t1","providerId":"p","modelId":"m",`+
		`"compactGate":{"contextWindow":8000,"outputLimit":1000,"threshold":80,"overhead":100,"keepRecent":2}}}`)
	call := func(step, in int) string {
		raw, _ := json.Marshal(map[string]any{"stepNumber": step, "messages": subagentTurns(8), "usage": map[string]any{"inputTokens": in, "outputTokens": 50}, "toolMessages": []any{}})
		out, err := b.TurnTaskRun(context.Background(), nodebridge.TurnTaskRunRequest{Op: "call", TaskID: "t1", CallOp: "compact", Req: raw})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if out := call(3, 100); out != `{}` {
		t.Errorf("under the trigger: %s", out)
	}
	if out := call(0, 7000); out != `{}` {
		t.Errorf("step 0: %s", out)
	}
	out := call(3, 7000)
	var resp struct {
		Messages []ai.ModelMessage `json:"messages"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil || len(resp.Messages) < 3 || calls != 1 {
		t.Fatalf("compact: %s (%v, %d calls)", out, err, calls)
	}
	// Step 4 drops under trigger (compaction converged), so step 5 can compact again after cooldown.
	if out := call(4, 2000); out != `{}` {
		t.Errorf("one step after a compaction: %s", out)
	}
	if out := call(5, 7000); !strings.HasPrefix(out, `{"messages":[`) || calls != 2 {
		t.Errorf("two steps after: %s", out)
	}
	if out := call(6, 2000); out != `{}` {
		t.Errorf("verify step 6: %s", out)
	}
	// A summary model other than the subagent's: uncompacted (G32e keeps
	// such a run on Node).
	tr.p.AutoCompactSettings = json.RawMessage(`{"summaryModel":"q:z"}`)
	if out := call(9, 7000); out != `{}` || calls != 2 {
		t.Errorf("other summary model: %s", out)
	}
	tr.p.AutoCompactSettings = json.RawMessage(`{"summaryModel":"p:m"}`)
	if out := call(11, 7000); !strings.HasPrefix(out, `{"messages":[`) || calls != 3 {
		t.Errorf("the subagent's own summary model: %s", out)
	}

	// Non-converging compaction suspends instead of looping every 2 steps, then re-arms on growth (Discord: xiaoyumuxi).
	pushLocal(t, b, "t3", `{"type":"setup","toolCallId":"call3","subagentMessageId":"subagent-t3-5","request":{"runId":"t3","providerId":"p","modelId":"m",`+
		`"compactGate":{"contextWindow":8000,"outputLimit":1000,"threshold":80,"overhead":100,"keepRecent":2}}}`)
	callT3 := func(step, in int) string {
		raw, _ := json.Marshal(map[string]any{"stepNumber": step, "messages": subagentTurns(8), "usage": map[string]any{"inputTokens": in, "outputTokens": 50}, "toolMessages": []any{}})
		out, err := b.TurnTaskRun(context.Background(), nodebridge.TurnTaskRunRequest{Op: "call", TaskID: "t3", CallOp: "compact", Req: raw})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	calls = 0
	if out := callT3(3, 7000); !strings.HasPrefix(out, `{"messages":[`) || calls != 1 {
		t.Fatalf("t3 step 3 compact: %s (%d)", out, calls)
	}
	if out := callT3(4, 7000); out != `{}` || calls != 1 {
		t.Fatalf("t3 step 4 should verify & suspend: %s (%d)", out, calls)
	}
	if out := callT3(5, 7000); out != `{}` || calls != 1 {
		t.Fatalf("t3 step 5 should stay suspended: %s (%d)", out, calls)
	}
	if out := callT3(7, 7700); !strings.HasPrefix(out, `{"messages":[`) || calls != 2 {
		t.Fatalf("t3 step 7 should re-arm on growth: %s (%d)", out, calls)
	}
	// Step 8 stays >= trigger and suspends again; reactive forced compaction at step 8
	// must bypass both cooldown and thrash suspension (Discord: SongRenShuo).
	if out := callT3(8, 7000); out != `{}` || calls != 2 {
		t.Fatalf("t3 step 8 should verify & suspend: %s (%d)", out, calls)
	}
	forceRaw, _ := json.Marshal(map[string]any{
		"stepNumber": 8, "messages": subagentTurns(8),
		"usage": map[string]any{"inputTokens": 7000, "outputTokens": 50}, "toolMessages": []any{},
		"force": true, "contextWindow": 5000,
	})
	if out, err := b.TurnTaskRun(context.Background(), nodebridge.TurnTaskRunRequest{Op: "call", TaskID: "t3", CallOp: "compact", Req: forceRaw}); err != nil || !strings.HasPrefix(string(out), `{"messages":[`) || calls != 3 {
		t.Fatalf("t3 forced reactive compact: %s %v (%d)", out, err, calls)
	}
	// Post-forced-compaction measurement drops under trigger -> subsequent step compacts normally.
	if out := callT3(9, 2000); out != `{}` || calls != 3 {
		t.Fatalf("t3 step 9 verify converged: %s (%d)", out, calls)
	}
	if out := callT3(10, 7000); !strings.HasPrefix(out, `{"messages":[`) || calls != 4 {
		t.Fatalf("t3 step 10 should compact after forced reset converged: %s (%d)", out, calls)
	}

	// No gate in the request: nothing to do.
	pushLocal(t, b, "t2", `{"type":"setup","toolCallId":"call2","subagentMessageId":"subagent-t2-5","request":{"runId":"t2"}}`)
	raw, _ := json.Marshal(map[string]any{"stepNumber": 3, "messages": subagentTurns(8)})
	if out, err := b.TurnTaskRun(context.Background(), nodebridge.TurnTaskRunRequest{Op: "call", TaskID: "t2", CallOp: "compact", Req: raw}); err != nil || string(out) != `{}` {
		t.Errorf("no gate: %s %v", out, err)
	}
}
