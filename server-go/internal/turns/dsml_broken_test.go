package turns

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

// WuSix's reply: a few words, then a DSML call with no invoke that the
// stream ended inside. It used to show as text, run nothing and end the turn.
func TestDSMLBrokenCallIsDroppedAndFlagged(t *testing.T) {
	leak := "查完就给结论。\n\n<｜｜DSML｜｜ calls>\n<｜DSML｜ parameter name=\"command\" string=\"true\""
	for _, n := range []int{1, 3, 7, 1000} {
		src := func(yield func(provider.StreamPart) bool) {
			parts := []provider.StreamPart{{Type: provider.StreamTextStart, ID: "t"}}
			for _, d := range chunked(leak, n) {
				parts = append(parts, provider.StreamPart{Type: provider.StreamTextDelta, ID: "t", Delta: d})
			}
			parts = append(parts, provider.StreamPart{Type: provider.StreamTextEnd, ID: "t"},
				provider.StreamPart{Type: provider.StreamFinish, FinishReason: &provider.FinishReason{Unified: provider.FinishStop}})
			for _, p := range parts {
				if !yield(p) {
					return
				}
			}
		}
		_, flag := withDSMLBroken(context.Background())
		var out []provider.StreamPart
		for p := range dsmlStreamResolved(src, nil, true, nil, flag) {
			out = append(out, p)
		}
		text, calls, _ := summarize(out)
		if text != "查完就给结论。\n\n" || len(calls) != 0 {
			t.Fatalf("chunk %d: text %q, %d calls", n, text, len(calls))
		}
		if !flag.Load() {
			t.Fatalf("chunk %d: broken call not flagged", n)
		}
	}
}

// A whole call still runs and sets no flag; prose stays as it was.
func TestDSMLBrokenFlagOnlyForBrokenCalls(t *testing.T) {
	for _, s := range []string{dsmlTwoCalls, "plain <b>text</b> here"} {
		src := func(yield func(provider.StreamPart) bool) {
			for _, p := range []provider.StreamPart{{Type: provider.StreamTextStart, ID: "t"}, {Type: provider.StreamTextDelta, ID: "t", Delta: s}, {Type: provider.StreamTextEnd, ID: "t"}} {
				if !yield(p) {
					return
				}
			}
		}
		_, flag := withDSMLBroken(context.Background())
		for range dsmlStreamResolved(src, nil, true, nil, flag) {
		}
		if flag.Load() {
			t.Fatalf("%q flagged", s)
		}
	}
	if dsmlBrokenFlag(context.Background()) != nil {
		t.Fatal("flag without withDSMLBroken")
	}
}

func TestStripBrokenLeakTail(t *testing.T) {
	for in, want := range map[string]string{
		"查完就给结论。\n\n<｜｜DSML｜｜ calls>\n<｜DSML｜ parameter name=\"command\" string=\"true\"": "查完就给结论。",
		"ok " + dsmlTwoCalls + " then <｜DSML｜ calls>\n<｜DSML｜ invoke name=\"Bash\"":       "ok " + dsmlTwoCalls + " then",
		"<｜DSML｜ calls> but no invoke at all":                                             "<｜DSML｜ calls> but no invoke at all",
		"<｜DSML｜ calls>\n<｜DSML｜ invoke name=\"Bash\"":                                    "<｜DSML｜ calls>\n<｜DSML｜ invoke name=\"Bash\"",
		"plain text": "plain text",
	} {
		if got := stripBrokenLeakTail(in); got != want {
			t.Errorf("%q: got %q", in, got)
		}
	}
}
