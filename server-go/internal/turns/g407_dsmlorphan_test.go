package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

// yetone/alma-releases#938: the tail of a call made as a real call.
const g407Tail = "\n</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n</｜DSML｜ calls>"

func TestG407OrphanClosersStream(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{g407Tail, ""},
		{"Done, the issue is open." + g407Tail, "Done, the issue is open."},
		{"</ | DSML |  parameter>\n</｜｜DSML｜｜invoke>＜/｜DSML｜function_calls＞\nNext I read the file.", "\nNext I read the file."},
		// A block after them is still recovered, its own closers kept.
		{g407Tail + "\nOn it.\n" + dsmlTwoCalls, "\nOn it.\n"},
	} {
		for _, n := range []int{1, 2, 5, 1000} {
			text, _, _ := summarize(runDSMLStream(chunked(c.in, n), provider.FinishStop))
			if text != c.want {
				t.Errorf("%q/%d: text %q, want %q", c.in, n, text, c.want)
			}
		}
	}
	// What only starts like one is released whole at the end.
	for _, s := range []string{"a </ b", "see </｜DSML｜ param", "x </｜DSML｜ parameters>", "</p> and </div>", "1 < 2"} {
		for _, n := range []int{1, 3, 1000} {
			if text, _, _ := summarize(runDSMLStream(chunked(s, n), provider.FinishStop)); text != s {
				t.Errorf("%q/%d: text %q", s, n, text)
			}
		}
	}
}

func TestG407OrphanClosersGenerate(t *testing.T) {
	res := dsmlGenerate(&provider.GenerateResult{
		Content: []provider.Content{
			{Type: provider.ContentText, Text: g407Tail},
			{Type: provider.StreamToolCall, ToolCallID: "c1", ToolName: "Bash", Input: `{}`},
			{Type: provider.ContentText, Text: "All set." + g407Tail},
		},
		FinishReason: provider.FinishReason{Unified: provider.FinishStop},
	}, nil)
	if len(res.Content) != 2 || res.Content[0].ToolCallID != "c1" || res.Content[1].Text != "All set." || res.FinishReason.Unified != provider.FinishStop {
		t.Fatalf("got %+v", res)
	}
}

func TestG407KillSwitch(t *testing.T) {
	t.Setenv("ALMA_NODE_DSML_ORPHAN_CLOSERS", "1")
	if text, _, _ := summarize(runDSMLStream(chunked("ok"+g407Tail, 3), provider.FinishStop)); text != "ok"+g407Tail {
		t.Fatalf("text %q", text)
	}
}
