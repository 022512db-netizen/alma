package turns

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

// The text from the reports: double full-width bars (#97, #113), ASCII bars
// with spaces and one "arguments" parameter (the Telegram screenshot).
const (
	dsmlDoubleBars = "<｜｜DSML｜｜ calls>\n<｜｜DSML｜｜ invoke name=\"Read\">\n<｜｜DSML｜｜ parameter name=\"file_path\" string=\"true\">V:\\example\\test.md</｜｜DSML｜｜ parameter>\n<｜｜DSML｜｜ parameter name=\"offset\" string=\"false\">1</｜｜DSML｜｜ parameter>\n</｜｜DSML｜｜ invoke>\n</｜｜DSML｜｜ calls>"
	dsmlASCIIArgs  = "< | DSML |  calls>\n< | DSML |  invoke name=\"Bash\">\n< | DSML |  parameter name=\"arguments\" string=\"false\">{\"command\": \"cat /etc/resolv.conf | grep -v '^#'\", \"description\": \"看本机 DNS 配置\", \"timeout\": 60000}</ | DSML |  parameter>\n</ | DSML |  invoke>\n</ | DSML |  calls>"
	dsmlTwoCalls   = "<｜DSML｜ calls>\n<｜DSML｜ invoke name=\"Bash\">\n<｜DSML｜ parameter name=\"command\" string=\"true\">which herdr</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n<｜DSML｜ invoke name=\"Bash\">\n<｜DSML｜ parameter name=\"command\" string=\"true\">echo a < b</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n</｜DSML｜ calls>"
)

func chunked(s string, n int) []string {
	rs := []rune(s)
	var out []string
	for i := 0; i < len(rs); i += n {
		j := min(i+n, len(rs))
		out = append(out, string(rs[i:j]))
	}
	return out
}

func runDSMLStream(deltas []string, finish string) []provider.StreamPart {
	src := func(yield func(provider.StreamPart) bool) {
		parts := []provider.StreamPart{{Type: provider.StreamStreamStart}, {Type: provider.StreamTextStart, ID: "t"}}
		for _, d := range deltas {
			parts = append(parts, provider.StreamPart{Type: provider.StreamTextDelta, ID: "t", Delta: d})
		}
		parts = append(parts, provider.StreamPart{Type: provider.StreamTextEnd, ID: "t"},
			provider.StreamPart{Type: provider.StreamFinish, FinishReason: &provider.FinishReason{Unified: finish}})
		for _, p := range parts {
			if !yield(p) {
				return
			}
		}
	}
	var out []provider.StreamPart
	for p := range dsmlStream(src, nil) {
		out = append(out, p)
	}
	return out
}

func summarize(parts []provider.StreamPart) (text string, calls []provider.StreamPart, finish string) {
	var sb strings.Builder
	for _, p := range parts {
		switch p.Type {
		case provider.StreamTextDelta:
			sb.WriteString(p.Delta)
		case provider.StreamToolCall:
			calls = append(calls, p)
		case provider.StreamFinish:
			finish = p.FinishReason.Unified
		}
	}
	return sb.String(), calls, finish
}

func TestDSMLStreamRecoversCalls(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		prefix string
		want   []string // name + input
	}{
		{"double full-width bars", dsmlDoubleBars, "", []string{`Read {"file_path":"V:\\example\\test.md","offset":1}`}},
		{"ascii bars, arguments object", dsmlASCIIArgs, "", []string{`Bash {"command":"cat /etc/resolv.conf | grep -v '^#'","description":"看本机 DNS 配置","timeout":60000}`}},
		{"two calls after prose", dsmlTwoCalls, "Let me check.\n\n", []string{`Bash {"command":"which herdr"}`, `Bash {"command":"echo a < b"}`}},
	}
	for _, tc := range cases {
		for _, n := range []int{1, 3, 7, 1000} {
			parts := runDSMLStream(chunked(tc.prefix+tc.text, n), provider.FinishStop)
			text, calls, finish := summarize(parts)
			if text != tc.prefix {
				t.Errorf("%s/%d: text = %q, want %q", tc.name, n, text, tc.prefix)
			}
			if finish != provider.FinishToolCalls {
				t.Errorf("%s/%d: finish = %q", tc.name, n, finish)
			}
			if len(calls) != len(tc.want) {
				t.Fatalf("%s/%d: %d calls, want %d", tc.name, n, len(calls), len(tc.want))
			}
			for i, c := range calls {
				if got := c.ToolName + " " + c.Input; got != tc.want[i] {
					t.Errorf("%s/%d: call %d = %s, want %s", tc.name, n, i, got, tc.want[i])
				}
				if c.ToolCallID == "" {
					t.Errorf("%s/%d: call %d has no id", tc.name, n, i)
				}
			}
			// Tool calls come after the text part closes.
			end := -1
			for i, p := range parts {
				if p.Type == provider.StreamTextEnd {
					end = i
				}
				if p.Type == provider.StreamToolInputStart && end < 0 {
					t.Errorf("%s/%d: tool input before text-end", tc.name, n)
				}
			}
		}
	}
}

func TestDSMLStreamLeavesOtherTextAlone(t *testing.T) {
	for _, s := range []string{
		"a < b and <div>html</div> and <| not dsml |>",
		"unterminated < | DSM",
		"<｜DSML｜ calls> but no invoke at all",
		"plain text",
	} {
		for _, n := range []int{1, 2, 1000} {
			text, calls, finish := summarize(runDSMLStream(chunked(s, n), provider.FinishStop))
			if text != s || len(calls) != 0 || finish != provider.FinishStop {
				t.Errorf("%q/%d: text=%q calls=%d finish=%s", s, n, text, len(calls), finish)
			}
		}
	}
}

func TestDSMLGenerate(t *testing.T) {
	res := dsmlGenerate(&provider.GenerateResult{
		Content:      []provider.Content{{Type: provider.ContentText, Text: "On it.\n" + dsmlTwoCalls}},
		FinishReason: provider.FinishReason{Unified: provider.FinishStop},
	}, nil)
	if res.FinishReason.Unified != provider.FinishToolCalls || len(res.Content) != 3 {
		t.Fatalf("got %+v", res)
	}
	if res.Content[0].Text != "On it." || res.Content[1].ToolName != "Bash" || res.Content[2].Input != `{"command":"echo a < b"}` {
		t.Fatalf("got %+v", res.Content)
	}
}

// WuSix (Discord): full-width angle brackets around full-width bars, and a
// bug report that quotes DSML with `invoke name="..."` — the quote stays text
// instead of turning into a call of a tool named "...".
func TestDSMLFullWidthBracketsAndUnknownTools(t *testing.T) {
	full := "＜｜｜DSML｜｜ calls＞\n＜｜｜DSML｜｜ invoke name=\"Bash\"＞\n＜｜｜DSML｜｜ parameter name=\"command\" string=\"true\"＞alma version＜/｜｜DSML｜｜ parameter＞\n＜/｜｜DSML｜｜ invoke＞\n＜/｜｜DSML｜｜ calls＞"
	known := dsmlToolNames([]provider.Tool{{Name: "Bash"}})
	for _, n := range []int{1, 3, 1000} {
		var text strings.Builder
		var calls []provider.StreamPart
		var finish string
		src := func(yield func(provider.StreamPart) bool) {
			parts := []provider.StreamPart{{Type: provider.StreamTextStart, ID: "t"}}
			for _, d := range chunked("查一下。\n"+full, n) {
				parts = append(parts, provider.StreamPart{Type: provider.StreamTextDelta, ID: "t", Delta: d})
			}
			parts = append(parts, provider.StreamPart{Type: provider.StreamTextEnd, ID: "t"}, provider.StreamPart{Type: provider.StreamFinish, FinishReason: &provider.FinishReason{Unified: provider.FinishStop}})
			for _, p := range parts {
				if !yield(p) {
					return
				}
			}
		}
		for p := range dsmlStream(src, known) {
			switch p.Type {
			case provider.StreamTextDelta:
				text.WriteString(p.Delta)
			case provider.StreamToolCall:
				calls = append(calls, p)
			case provider.StreamFinish:
				finish = p.FinishReason.Unified
			}
		}
		if len(calls) != 1 || calls[0].ToolName != "Bash" || calls[0].Input != `{"command":"alma version"}` || strings.Contains(text.String(), "DSML") || finish != provider.FinishToolCalls {
			t.Fatalf("chunk %d: text=%q calls=%+v finish=%s", n, text.String(), calls, finish)
		}
	}

	quoted := "模型输出了：\n<｜DSML｜ calls>\n<｜DSML｜ invoke name=\"...\">\n<｜DSML｜ parameter name=\"command\">...</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n</｜DSML｜ calls>\n就这样。"
	res := dsmlGenerate(&provider.GenerateResult{
		Content:      []provider.Content{{Type: provider.ContentText, Text: quoted}},
		FinishReason: provider.FinishReason{Unified: provider.FinishStop},
	}, known)
	if len(res.Content) != 1 || res.Content[0].Text != quoted || res.FinishReason.Unified != provider.FinishStop {
		t.Fatalf("quoted DSML changed: %+v", res)
	}
}
