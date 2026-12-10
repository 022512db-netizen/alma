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

func TestQwenAndDeepSeekTokenRecovery(t *testing.T) {
	run := func(payload string, size int, known dsmlKnown, allowJSON bool) (string, []provider.StreamPart, string) {
		src := func(yield func(provider.StreamPart) bool) {
			parts := []provider.StreamPart{{Type: provider.StreamStreamStart}, {Type: provider.StreamTextStart, ID: "t"}}
			for _, d := range chunked(payload, size) {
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
		var out []provider.StreamPart
		for p := range dsmlStreamOpts(src, known, allowJSON) {
			out = append(out, p)
		}
		return summarize(out)
	}
	knownRead := dsmlToolNames([]provider.Tool{{Name: "Read"}})
	knownBash := dsmlToolNames([]provider.Tool{{Name: "Bash"}})

	// Qwen3-Coder XML recovered in both native and hermes modes.
	qwenXML := "先看一下。\n<tool_call>\n<function=Read>\n<parameter=file_path>\nsrc/app.ts\n</parameter>\n<parameter=offset>\n10\n</parameter>\n</function>\n</tool_call>"
	for _, allowJSON := range []bool{true, false} {
		for _, n := range []int{1, 3, 1000} {
			text, calls, finish := run(qwenXML, n, knownRead, allowJSON)
			if text != "先看一下。\n" || len(calls) != 1 || calls[0].ToolName != "Read" || calls[0].Input != `{"file_path":"src/app.ts","offset":"10"}` || finish != provider.FinishToolCalls {
				t.Fatalf("qwenXML allowJSON=%v n=%d: text=%q calls=%+v finish=%q", allowJSON, n, text, calls, finish)
			}
		}
	}

	// Qwen JSON <tool_call> with literal </tool_call> inside string: recovered only when allowJSON=true.
	qwenJSON := "Checking.\n<tool_call>\n{\"name\": \"Bash\", \"arguments\": {\"command\": \"echo </tool_call>\"}}\n</tool_call>"
	for _, n := range []int{1, 4, 1000} {
		text, calls, finish := run(qwenJSON, n, knownBash, true)
		if text != "Checking.\n" || len(calls) != 1 || calls[0].ToolName != "Bash" || calls[0].Input != `{"command":"echo </tool_call>"}` || finish != provider.FinishToolCalls {
			t.Fatalf("qwenJSON n=%d: text=%q calls=%+v finish=%q", n, text, calls, finish)
		}
	}
	text, calls, finish := run(qwenJSON, 5, knownBash, false)
	if len(calls) != 0 || text != qwenJSON || finish != provider.FinishStop {
		t.Fatalf("qwenJSON under hermes should pass through: text=%q calls=%+v finish=%q", text, calls, finish)
	}

	// DeepSeek V3/R1 raw special tokens.
	dsTok := "<｜tool▁calls▁begin｜><｜tool▁call▁begin｜>function<｜tool▁sep｜>Bash\n```json\n{\"command\":\"ls -la\"}\n```<｜tool▁call▁end｜><｜tool▁calls▁end｜>"
	for _, n := range []int{2, 7, 1000} {
		text, calls, finish := run(dsTok, n, knownBash, true)
		if text != "" || len(calls) != 1 || calls[0].ToolName != "Bash" || calls[0].Input != `{"command":"ls -la"}` || finish != provider.FinishToolCalls {
			t.Fatalf("dsTok n=%d: text=%q calls=%+v finish=%q", n, text, calls, finish)
		}
	}

	// Single-quoted DSML attributes.
	sq := "<｜DSML｜ calls><｜DSML｜ invoke name='Bash'><｜DSML｜ parameter name='command' string='true'>pwd</｜DSML｜ parameter></｜DSML｜ invoke></｜DSML｜ calls>"
	_, calls, finish = run(sq, 3, knownBash, true)
	if len(calls) != 1 || calls[0].ToolName != "Bash" || calls[0].Input != `{"command":"pwd"}` || finish != provider.FinishToolCalls {
		t.Fatalf("single-quoted DSML: calls=%+v finish=%q", calls, finish)
	}

	// Unknown tool prose & prototype keys stay untouched.
	prose := `Use <tool_call>{"name":"example_tool","arguments":{}}</tool_call> and <table>x</table>.`
	text, calls, finish = run(prose, 3, knownBash, true)
	if len(calls) != 0 || text != prose || finish != provider.FinishStop {
		t.Fatalf("prose changed: text=%q calls=%+v finish=%q", text, calls, finish)
	}
	proto := `<tool_call>{"name":"Bash","arguments":{"command":"ls","__proto__":{"x":1}}}</tool_call>`
	text, calls, _ = run(proto, 4, knownBash, true)
	if len(calls) != 0 || text != proto {
		t.Fatalf("proto leaked: text=%q calls=%+v", text, calls)
	}

	// Multiple blocks in wrapGenerate.
	multi := "Two:\n<tool_call>{\"name\":\"Read\",\"arguments\":{\"file_path\":\"a.ts\"}}</tool_call>\n<tool_call><function=Read><parameter=file_path>b.ts</parameter></function></tool_call>"
	res := dsmlGenerate(&provider.GenerateResult{
		Content:      []provider.Content{{Type: provider.ContentText, Text: multi}},
		FinishReason: provider.FinishReason{Unified: provider.FinishStop},
	}, knownRead)
	if res.FinishReason.Unified != provider.FinishToolCalls || len(res.Content) != 3 ||
		res.Content[1].Input != `{"file_path":"a.ts"}` || res.Content[2].Input != `{"file_path":"b.ts"}` {
		t.Fatalf("multi generate: %+v", res)
	}

	// Leaked tool-name aliases are canonicalized & invalid JSON regex backslash escapes preserved.
	knownAliased, canonicalizeAliased := dsmlToolResolver([]provider.Tool{{Name: "Bash"}, {Name: "Read"}, {Name: "Grep"}})
	aliased := "<tool_call>{\"name\":\"bash\",\"arguments\":{\"command\":\"ls\"}}</tool_call>\n" +
		"<｜DSML｜ calls><｜DSML｜ invoke name=\"read_file\"><｜DSML｜ parameter name=\"file_path\" string=\"true\">x.ts</｜DSML｜ parameter></｜DSML｜ invoke></｜DSML｜ calls>\n" +
		"<tool_call>{\"name\":\"Grep\",\"arguments\":{\"pattern\":\"\\d+\\s+\"}}</tool_call>"
	res = dsmlGenerateResolved(&provider.GenerateResult{
		Content:      []provider.Content{{Type: provider.ContentText, Text: aliased}},
		FinishReason: provider.FinishReason{Unified: provider.FinishStop},
	}, knownAliased, true, canonicalizeAliased)
	if res.FinishReason.Unified != provider.FinishToolCalls || len(res.Content) != 3 ||
		res.Content[0].ToolName != "Bash" || res.Content[0].Input != `{"command":"ls"}` ||
		res.Content[1].ToolName != "Read" || res.Content[1].Input != `{"file_path":"x.ts"}` ||
		res.Content[2].ToolName != "Grep" || res.Content[2].Input != `{"pattern":"\\d+\\s+"}` {
		t.Fatalf("aliased+regex generate: %+v", res)
	}
	dots := `Example <tool_call>{"name":"...","arguments":{}}</tool_call> and <tool_call>{"name":"example_tool","arguments":{}}</tool_call>`
	text, calls, finish = run(dots, 4, knownAliased, true)
	if len(calls) != 0 || text != dots || finish != provider.FinishStop {
		t.Fatalf("aliased prose changed: text=%q calls=%+v finish=%q", text, calls, finish)
	}
}

// Discord: WuSix — DeepSeek wrote the call in the tag's attributes and
// closed it twice; the raw text stayed in the reply and no tool ran.
func TestToolCallAttributeFormAndStrayClose(t *testing.T) {
	run := func(payload string, size int, allowJSON bool) (string, []provider.StreamPart, string) {
		src := func(yield func(provider.StreamPart) bool) {
			parts := []provider.StreamPart{{Type: provider.StreamStreamStart}, {Type: provider.StreamTextStart, ID: "t"}}
			for _, d := range chunked(payload, size) {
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
		var out []provider.StreamPart
		for p := range dsmlStreamOpts(src, dsmlToolNames([]provider.Tool{{Name: "Bash"}}), allowJSON) {
			out = append(out, p)
		}
		return summarize(out)
	}
	leak := "\n<tool_call name=\"Bash\" arguments={\"command\":\"cd /d/picturea && grep -n x src/App.tsx | head -40 2>&1 > out.txt\",\"description\":\"看 App 主体与配置\",\"run_in_background\":false}></tool_call>\n</tool_call>"
	want := `{"command":"cd /d/picturea && grep -n x src/App.tsx | head -40 2>&1 > out.txt","description":"看 App 主体与配置","run_in_background":false}`
	for _, allowJSON := range []bool{true, false} {
		for _, n := range []int{1, 2, 5, 13, 1000} {
			text, calls, finish := run(leak, n, allowJSON)
			if strings.TrimSpace(text) != "" || len(calls) != 1 || calls[0].ToolName != "Bash" || calls[0].Input != want || finish != provider.FinishToolCalls {
				t.Fatalf("allowJSON=%v n=%d: text=%q calls=%+v finish=%q", allowJSON, n, text, calls, finish)
			}
		}
	}
	// Quoted arguments and a self-closed tag.
	for _, payload := range []string{
		`<tool_call name="Bash" arguments="{\"command\":\"ls\"}"/>`,
		`<tool_call name='Bash' arguments='{"command":"ls"}'></tool_call>`,
		"<tool_call name=\"Bash\">{\"command\":\"ls\"}</tool_call>",
	} {
		for _, n := range []int{1, 4, 1000} {
			text, calls, _ := run(payload, n, true)
			if text != "" || len(calls) != 1 || calls[0].Input != `{"command":"ls"}` {
				t.Fatalf("%s n=%d: text=%q calls=%+v", payload, n, text, calls)
			}
		}
	}
	// An unknown tool, and prose that only mentions the tag, stay text.
	for _, payload := range []string{
		`<tool_call name="Nope" arguments={"x":1}></tool_call>`,
		"Use <tool_call name=...> only in examples.",
	} {
		text, calls, _ := run(payload, 3, true)
		if text != payload || len(calls) != 0 {
			t.Fatalf("%q: text=%q calls=%+v", payload, text, calls)
		}
	}
	// Prose after the call survives; the stray close does not.
	text, calls, _ := run(`<tool_call name="Bash" arguments={"command":"ls"}></tool_call></tool_call>`+"\n然后继续。", 3, true)
	if len(calls) != 1 || strings.TrimSpace(text) != "然后继续。" {
		t.Fatalf("after: text=%q calls=%+v", text, calls)
	}
}

// Discord: WuSix — a DSML "arguments" parameter wrapping the real ones
// ended at the first inner close, so Bash got {"arguments":"<｜DSML｜ parameter…"}.
func TestDSMLWrapperParameter(t *testing.T) {
	block := "<｜DSML｜function_calls>\n<｜DSML｜invoke name=\"Bash\">\n<｜DSML｜parameter name=\"arguments\" string=\"false\">\n<｜DSML｜ parameter name=\"description\" string=\"true\">统计状态数量与文件体积</｜DSML｜parameter>\n<｜DSML｜parameter name=\"command\" string=\"true\">wc -l a.txt</｜DSML｜parameter>\n</｜DSML｜parameter>\n</｜DSML｜invoke>\n</｜DSML｜function_calls>"
	_, _, calls, ok := splitDSMLText(block, dsmlToolNames([]provider.Tool{{Name: "Bash"}}))
	if !ok || len(calls) != 1 || calls[0].Input != `{"description":"统计状态数量与文件体积","command":"wc -l a.txt"}` {
		t.Fatalf("calls=%+v ok=%v", calls, ok)
	}
}

// Discord: WuSix — a chart written as a tag of the tool's name
// (<barChart …>) stayed in the reply as text and no chart was drawn.
func TestGenUITagForm(t *testing.T) {
	run := func(payload string, size int) (string, []provider.StreamPart, string) {
		src := func(yield func(provider.StreamPart) bool) {
			parts := []provider.StreamPart{{Type: provider.StreamStreamStart}, {Type: provider.StreamTextStart, ID: "t"}}
			for _, d := range chunked(payload, size) {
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
		var out []provider.StreamPart
		tools := []provider.Tool{{Name: "Bash"}, {Name: "barChart"}, {Name: "pieChart"}, {Name: "widgetRenderer"}}
		for p := range dsmlStreamOpts(src, dsmlToolNames(tools), true) {
			out = append(out, p)
		}
		return summarize(out)
	}
	chart := `{"title":"销量","description":"按季度 > 0","data":[{"label":"Q1","value":3},{"label":"Q2","value":5}]}`
	for _, c := range []struct{ payload, name, want string }{
		{`<barChart title="销量" description="按季度 > 0" data=[{"label":"Q1","value":3},{"label":"Q2","value":5}] />`, "barChart", chart},
		{`<barChart title="销量" description="按季度 > 0" data='[{"label":"Q1","value":3},{"label":"Q2","value":5}]'></barChart>`, "barChart", chart},
		{`<barChart title="销量" description="按季度 > 0" data=[{"label":"Q1","value":3},{"label":"Q2","value":5}]>`, "barChart", chart},
		{"<pieChart>\n" + chart + "\n</pieChart>", "pieChart", chart},
		{`<pieChart arguments=` + chart + `/>`, "pieChart", chart},
		{"<widgetRenderer title=\"T\" description=\"D\">\n<div class=\"a\">x > y</div>\n</widgetRenderer>", "widgetRenderer", `{"title":"T","description":"D","html":"<div class=\"a\">x > y</div>"}`},
	} {
		for _, n := range []int{1, 3, 7, 1000} {
			text, calls, finish := run("看图：\n"+c.payload+"\n就这些。", n)
			if len(calls) != 1 || calls[0].ToolName != c.name || calls[0].Input != c.want || finish != provider.FinishToolCalls ||
				!strings.HasPrefix(text, "看图：") || !strings.HasSuffix(strings.TrimSpace(text), "就这些。") || strings.Contains(text, "Chart") {
				t.Fatalf("%s n=%d: text=%q calls=%+v finish=%q", c.payload, n, text, calls, finish)
			}
		}
	}
	// Prose that names a tag, an undeclared one, and html-ish text stay text.
	for _, payload := range []string{
		"用 <barChart> 画柱状图。",
		`<lineChart title="x" data=[]/>`,
		"<b>bold</b> and <bar>x</bar>",
		"a <pie> b",
	} {
		for _, n := range []int{1, 4, 1000} {
			text, calls, _ := run(payload, n)
			if text != payload || len(calls) != 0 {
				t.Fatalf("%q n=%d: text=%q calls=%+v", payload, n, text, calls)
			}
		}
	}
}
