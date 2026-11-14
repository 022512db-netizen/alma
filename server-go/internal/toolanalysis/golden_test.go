package toolanalysis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

type goldenCase struct {
	Op           string                                               `json:"op"`
	Name         string                                               `json:"name"`
	Platform     string                                               `json:"platform"`
	Relay        bool                                                 `json:"relay"`
	Message      string                                               `json:"message"`
	Model        string                                               `json:"model"`
	Context      []ContextMessage                                     `json:"context"`
	MCPTools     []struct{ ID, Name, Description, ServerName string } `json:"mcpTools"`
	Content      []struct{ Type, Text string }                        `json:"content"`
	Usage        struct{ InputTokens, OutputTokens *int }             `json:"usage"`
	Throw        string                                               `json:"throw"`
	ProviderNull bool                                                 `json:"providerNull"`
	ShowSystem   bool                                                 `json:"showSystem"`
	Text         string                                               `json:"text"`
	Max          int                                                  `json:"max"`
}

var errTestDefer = errors.New("test defer")

func runCase(c goldenCase) string {
	out := jsonx.NewObject()
	out.Set("name", c.Name)
	if c.Op == "excerpt" {
		out.Set("out", ExcerptText(c.Text, c.Max))
		return jsonx.MarshalString(out)
	}
	var mcp []MCPTool
	for _, t := range c.MCPTools {
		mcp = append(mcp, MCPTool{ID: t.ID, Name: t.Name, Description: t.Description, ServerName: t.ServerName})
	}
	var system, prompt string
	called := false
	gen := func(_ context.Context, _, _, s, p string) (*Response, bool, error) {
		called, system, prompt = true, s, p
		if c.Throw != "" {
			return nil, true, errors.New(c.Throw)
		}
		if c.ProviderNull {
			return nil, false, nil
		}
		step := &ai.StepResult{Usage: ai.Usage{InputTokens: c.Usage.InputTokens, OutputTokens: c.Usage.OutputTokens}}
		for _, p := range c.Content {
			step.Content = append(step.Content, ai.StreamPart{Type: p.Type, Text: p.Text})
		}
		return responseOf(&ai.GenerateTextResult{Steps: []*ai.StepResult{step}}), true, nil
	}
	in := Input{
		Message: c.Message, Context: c.Context, MCPTools: mcp, Model: c.Model,
		Darwin:         c.Platform == "darwin",
		RelayConnected: func() bool { return c.Relay },
		Parse:          embeddings.ParseModelString,
	}
	res, err := Analyze(context.Background(), gen, in, func(err error) bool { return errors.Is(err, errTestDefer) })
	if err != nil {
		return "error: " + err.Error()
	}
	// TS: getAIModelByProviderId is null before generateText is reached.
	if c.ProviderNull {
		called = false
	}
	if called {
		sum := sha256.Sum256([]byte(system))
		out.Set("systemSha", hex.EncodeToString(sum[:]))
		if c.ShowSystem {
			out.Set("system", system)
		}
		out.Set("prompt", prompt)
	}
	out.Set("result", res.JSON())
	return jsonx.MarshalString(out)
}

// TestGolden runs testdata/cases.json through the port and compares each
// line to testdata/golden.jsonl, which electron/tool-analysis.golden.test.ts
// writes from the TypeScript (TOOL_ANALYSIS_GOLDEN_UPDATE=1).
func TestGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	goldenRaw, err := os.ReadFile("testdata/golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases.json %d", len(golden), len(cases))
	}
	for i, c := range cases {
		got := runCase(c)
		if got != golden[i] {
			at := 0
			for at < len(got) && at < len(golden[i]) && got[at] == golden[i][at] {
				at++
			}
			from := at - 80
			if from < 0 {
				from = 0
			}
			clip := func(s string) string {
				if from >= len(s) {
					return ""
				}
				s = s[from:]
				if len(s) > 240 {
					s = s[:240]
				}
				return s
			}
			t.Errorf("%s, from byte %d:\n got  %s\n want %s", c.Name, at, clip(got), clip(golden[i]))
		}
	}
}
