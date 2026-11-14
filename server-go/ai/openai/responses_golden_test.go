package openai

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/internal/golden"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// TestResponsesGolden replays testdata/cases/openai-responses against
// createOpenAI({apiKey:'test-key', baseURL:'https://api.openai.test/v1',
// ...settings}).responses(modelId) with generateId = () => 'id-' + n++.
func TestResponsesGolden(t *testing.T) {
	for _, c := range golden.Load(t, "openai-responses") {
		t.Run(c.Name, func(t *testing.T) {
			var s chatCaseSettings
			c.Field("settings", &s)
			fetch, rec := golden.Serve(t, c)
			key := "test-key"
			p := New(Settings{
				APIKey: &key, BaseURL: "https://api.openai.test/v1", Fetch: fetch,
				Organization: s.Organization, Project: s.Project, Headers: s.Headers,
				Getenv: func(string) (string, bool) { return "", false },
			})
			cfg := p.config("responses")
			cfg.FileIDPrefixes = []string{"file-"}
			n := 0
			cfg.GenerateID = func() string {
				id := "id-" + strconv.Itoa(n)
				n++
				return id
			}
			modelID := c.String("modelId")
			if modelID == "" {
				modelID = "gpt-4o"
			}
			got := golden.RunModel(t, NewResponsesModel(modelID, cfg), c, rec)
			// An Error in a stream error part renders through lib.mjs
			// errorJSON (statusCode/isRetryable included).
			if parts, ok := got["stream"].([]provider.StreamPart); ok {
				for i, sp := range parts {
					if err, ok := sp.Error.(error); ok {
						parts[i].Error = golden.ErrorJSON(err)
					}
				}
			}
			compareResponsesGolden(t, c.Name, got)
		})
	}
}

// compareResponsesGolden is golden.Compare, except that the cause text after
// "\nError message: " in a TypeValidationError (zod issues) or JSONParseError
// (V8 SyntaxError) message, which Go does not reproduce, is cut from both
// sides.
func compareResponsesGolden(t *testing.T, name string, got any) {
	t.Helper()
	path := filepath.Join(golden.Dir(), "golden", "openai-responses", name+".json")
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s: %v", path, err)
	}
	if !strings.Contains(string(want), "AI_TypeValidationError") && !strings.Contains(string(want), "AI_JSONParseError") {
		golden.Compare(t, "openai-responses", name, got)
		return
	}
	cut := func(b []byte) []byte {
		v, err := jsjson.Decode(b)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		return jsjson.MustMarshal(cutValidationDetail(v))
	}
	gb, err := jsjson.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if diff := golden.Diff(cut(want), cut(gb)); diff != "" {
		if os.Getenv("GOLDEN_DUMP") != "" {
			os.WriteFile(path+".got", gb, 0o644)
		}
		t.Errorf("openai-responses/%s mismatch:\n%s", name, diff)
	}
}

func cutValidationDetail(v any) any {
	switch t := v.(type) {
	case *jsjson.Object:
		if n := t.GetString("name"); n == "AI_TypeValidationError" || n == "AI_JSONParseError" {
			msg := t.GetString("message")
			if i := strings.Index(msg, "\nError message: "); i >= 0 {
				t.Set("message", msg[:i])
			}
		}
		for _, k := range t.Keys() {
			x, _ := t.Get(k)
			t.Set(k, cutValidationDetail(x))
		}
	case []any:
		for i, x := range t {
			t[i] = cutValidationDetail(x)
		}
	}
	return v
}
