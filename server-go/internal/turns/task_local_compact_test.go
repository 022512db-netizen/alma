package turns

import (
	"context"
	"encoding/json"
	"errors"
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
	if out := call(4, 7000); out != `{}` {
		t.Errorf("one step after a compaction: %s", out)
	}
	if out := call(5, 7000); !strings.HasPrefix(out, `{"messages":[`) || calls != 2 {
		t.Errorf("two steps after: %s", out)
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

	// No gate in the request: nothing to do.
	pushLocal(t, b, "t2", `{"type":"setup","toolCallId":"call2","subagentMessageId":"subagent-t2-5","request":{"runId":"t2"}}`)
	raw, _ := json.Marshal(map[string]any{"stepNumber": 3, "messages": subagentTurns(8)})
	if out, err := b.TurnTaskRun(context.Background(), nodebridge.TurnTaskRunRequest{Op: "call", TaskID: "t2", CallOp: "compact", Req: raw}); err != nil || string(out) != `{}` {
		t.Errorf("no gate: %s %v", out, err)
	}
}
