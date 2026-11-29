package turns

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/compaction"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// c9Input is a turn-start input whose summary model only Node builds.
func c9Input(node string) []byte {
	var msgs []string
	for i := 0; i < 4; i++ {
		pad := strings.Repeat(" filler", 200)
		msgs = append(msgs,
			fmt.Sprintf(`{"id":"u%d","role":"user","parts":[{"type":"text","text":"q%d%s"}]}`, i, i, pad),
			fmt.Sprintf(`{"id":"a%d","role":"assistant","parts":[{"type":"text","text":"r%d%s"}]}`, i, i, pad))
	}
	return []byte(`{"messages":[` + strings.Join(msgs, ",") + `],"systemPrompt":"","targetTokenLimit":0,"keepRecentMessages":1,` +
		`"summary":{"providerId":"plugin:p:sum","modelId":"m","node":"` + node + `"},"archive":{"root":"","enabled":false}}`)
}

func TestC9PlanViaNode(t *testing.T) {
	type call struct{ id, instructions, prompt string }
	var calls []call
	var answer func(n int) (string, error)
	r := &Runner{NodeSummary: func(ctx context.Context, id, instructions, prompt, transcript, previousSummary string) (string, error) {
		calls = append(calls, call{id, instructions, prompt})
		return answer(len(calls))
	}}
	run := func() *UICompactResult {
		t.Helper()
		calls = nil
		ui, sum, ok := r.planCompactInput("t1", c9Input("s7"), "[AutoCompact]")
		if !ok {
			t.Fatal("Go did not take a compaction with Node's summary model")
		}
		pl, err := planUICompaction(ui)
		if err != nil {
			t.Fatal(err)
		}
		return pl.run(context.Background(), sum)
	}

	answer = func(int) (string, error) { return "## sum", nil }
	res := run()
	if !res.Success || !strings.HasPrefix(res.Summary, compaction.ActiveWorkHeading) || !strings.Contains(res.Summary, "\n## sum") || len(calls) != 1 || calls[0].id != "s7" ||
		calls[0].instructions == "" || !strings.Contains(calls[0].prompt, "q0") {
		t.Fatalf("success: %+v calls %+v", res, calls)
	}
	// One retry, then compactContext's error: an Error's message as it is
	// ("" included), any other thrown value "Unknown error during compaction".
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&nodebridge.SummaryError{IsError: true, Message: "refused"}, "refused"},
		{&nodebridge.SummaryError{IsError: true, Message: ""}, ""},
		{&nodebridge.SummaryError{String: "[object Object]"}, "Unknown error during compaction"},
		{errors.New("nodebridge: Node server is not running"), "nodebridge: Node server is not running"},
	} {
		answer = func(int) (string, error) { return "", tc.err }
		res := run()
		if res.Success || res.Error != tc.want || len(calls) != 2 {
			t.Errorf("%v: success=%v error=%q calls=%d", tc.err, res.Success, res.Error, len(calls))
		}
	}
	// The retry's answer stands.
	answer = func(n int) (string, error) {
		if n == 1 {
			return "  ", nil
		}
		return "## second", nil
	}
	if res := run(); !res.Success || !strings.Contains(res.Summary, "\n## second") || len(calls) != 2 {
		t.Fatalf("retry: %+v", res)
	}
}

func TestC9PlanViaNodeRefuses(t *testing.T) {
	if _, _, ok := (&Runner{}).planCompactInput("t", c9Input("s1"), "[AutoCompact]"); ok {
		t.Fatal("no callback: Node compacts")
	}
	r := &Runner{NodeSummary: func(context.Context, string, string, string, string, string) (string, error) { return "", nil }}
	if _, _, ok := r.planCompactInput("t", c9Input(""), "[AutoCompact]"); ok {
		t.Fatal("neither a provider nor a Node model: Node compacts")
	}
	for _, env := range []string{"ALMA_NODE_COMPACT_CALLBACK", "ALMA_NODE_COMPACT"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "1")
			if _, _, ok := r.planCompactInput("t", c9Input("s1"), "[AutoCompact]"); ok {
				t.Fatal("kill switch")
			}
		})
	}
}
