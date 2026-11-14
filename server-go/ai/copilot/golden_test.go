package copilot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/internal/golden"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// Goldens come from testdata/gen/gen.mts, which runs electron/copilot-sdk
// against the same case files.

type caseSettings struct {
	Name    string            `json:"name"`
	APIKey  string            `json:"apiKey"`
	BaseURL string            `json:"baseURL"`
	Headers map[string]string `json:"headers"`
}

func loadCases(t *testing.T) []golden.Case {
	t.Helper()
	dir := filepath.Join("testdata", "cases")
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []golden.Case
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		c := golden.Case{Name: strings.TrimSuffix(e.Name(), ".json"), Pkg: "copilot"}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		if err := json.Unmarshal(b, &c.Raw); err != nil {
			t.Fatal(err)
		}
		if c.Mode == "" {
			c.Mode = "stream"
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) == 0 {
		t.Fatalf("no cases in %s", dir)
	}
	return out
}

func TestCopilotGolden(t *testing.T) {
	for _, c := range loadCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			fetch, rec := golden.Serve(t, c)
			var cs caseSettings
			c.Field("settings", &cs)
			p := New(Settings{Name: cs.Name, APIKey: cs.APIKey, BaseURL: cs.BaseURL, Headers: cs.Headers, Fetch: fetch,
				GenerateID: func() string { return "0000000000000000" }})
			var model provider.LanguageModel = p.Chat(c.String("modelId"))
			if c.String("api") == "responses" {
				model = p.Responses(c.String("modelId"))
			}
			compare(t, c.Name, golden.RunModel(t, model, c, rec))
		})
	}
}

func compare(t *testing.T, name string, got any) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".json")
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s: %v", path, err)
	}
	gb, err := jsjson.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if diff := golden.Diff(want, gb); diff != "" {
		if os.Getenv("GOLDEN_DUMP") != "" {
			os.WriteFile(path+".got", gb, 0o644)
		}
		t.Errorf("%s mismatch:\n%s", name, diff)
	}
}

func TestProviderNames(t *testing.T) {
	p := New(Settings{})
	if got := p.Chat("m").Provider(); got != "openai-compatible.chat" {
		t.Errorf("chat provider = %q", got)
	}
	if got := p.Responses("m").Provider(); got != "openai-compatible.responses" {
		t.Errorf("responses provider = %q", got)
	}
	if got := p.LanguageModel("m").Provider(); got != "openai-compatible.chat" {
		t.Errorf("languageModel provider = %q", got)
	}
	q := New(Settings{Name: "github-copilot"})
	if got := q.Responses("m").Provider(); got != "github-copilot.responses" {
		t.Errorf("named responses provider = %q", got)
	}
}
