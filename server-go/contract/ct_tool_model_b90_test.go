//go:build contract

package contract

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtToolModelTestB90 pins POST /api/tool-model/test byte for byte across
// Node and Go (internal/toolanalysis): the request that reaches the model
// (system prompt, user prompt, options) and the answer, for a hit, a second
// hit, a wrong pick, MCP-free filtering, an unparseable answer, reasoning
// candidates and a provider error. totalTimeMs and the per-run provider id
// are normalized. The system prompt is platform-specific; the golden is
// recorded on darwin (mac1/mac2), tool_model_test_b90.linux.golden on
// ubuntu-wsl's WSL.
func TestCtToolModelTestB90(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	pid := model[:strings.IndexByte(model, ':')]
	probe := mockllm.MatchUserText("~/Downloads")
	norm := func(s string) string { return strings.ReplaceAll(s, pid, "<pid>") }

	var lines []string
	for _, sc := range []struct {
		name  string
		reply mockllm.Reply
	}{
		{"bash", mockllm.Reply{Text: `{"tools":["Bash"],"reasoning":"count folders"}`}},
		{"glob-fenced", mockllm.Reply{Text: "Sure:\n```json\n{\"tools\":[\"glob\",\"Read\",\"Read\"],\"reasoning\":\"list\"}\n```"}},
		{"wrong", mockllm.Reply{Text: `{"tools":["Skill"],"reasoning":"look it up"}`}},
		{"bash-output-fill", mockllm.Reply{Text: `{"tools":["BashOutput","NoSuchTool"]}`}},
		{"unparseable", mockllm.Reply{Text: "I would use the shell."}},
		{"empty", mockllm.Reply{Text: ""}},
		{"reasoning-json", mockllm.Reply{Reasoning: `{"tools":["Bash"],"reasoning":"from thinking"}`, Text: "done"}},
		{"usage", mockllm.Reply{Text: `{"tools":["Glob"]}`, Usage: &mockllm.Usage{Input: 1234, Output: 56}}},
		{"provider-400", mockllm.Reply{Status: 400, ErrorMessage: "bad request from mock"}},
	} {
		llm.Reset()
		llm.On(probe, sc.reply)
		// route: POST /api/tool-model/test
		res := c.post("/api/tool-model/test", map[string]any{"model": model}).Want(200).Obj()
		if m, ok := res["metrics"].(map[string]any); ok {
			if _, ok := m["totalTimeMs"].(float64); !ok {
				t.Fatalf("%s: totalTimeMs %v", sc.name, m["totalTimeMs"])
			}
			m["totalTimeMs"] = 0
		}
		rb, _ := json.Marshal(res)
		lines = append(lines, sc.name+" response "+norm(string(rb)))
		reqs := llm.RequestsOf(mockllm.KindChat)
		if len(reqs) == 0 {
			t.Fatalf("%s: no request reached the model", sc.name)
		}
		// Only the first: the AI SDK and toolgen agree on retries separately.
		qb, _ := json.Marshal(reqs[0].JSON)
		lines = append(lines, sc.name+" request "+norm(string(qb)))
	}
	// The tool list in the prompt follows the platform (macOS-only tools):
	// darwin keeps the original golden, other systems their own.
	golden := "tool_model_test_b90.golden"
	if runtime.GOOS != "darwin" {
		golden = "tool_model_test_b90." + runtime.GOOS + ".golden"
	}
	goldenCompare(t, golden, lines)
}
