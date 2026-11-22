package turns

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

func TestPromptCacheApplyCaching(t *testing.T) {
	t.Setenv("ALMA_NO_OPENAI_CACHE_CONTROL", "")
	const in = `[{"role":"system","content":"s1"},{"role":"system","content":"s2"},{"role":"system","content":"s3"},
		{"role":"user","content":[{"type":"text","text":"a"}]},
		{"role":"assistant","content":[{"type":"text","text":"b"},{"type":"text","text":"c","providerOptions":{"anthropic":{"x":1}}}]},
		{"role":"user","content":"d"}]`
	for _, c := range []struct {
		typ  string
		want string
	}{
		{"custom", `[{"role":"system","content":"s1","providerOptions":M},{"role":"system","content":"s2","providerOptions":M},{"role":"system","content":"s3"},{"role":"user","content":[{"type":"text","text":"a"}]},{"role":"assistant","content":[{"type":"text","text":"b"},{"type":"text","text":"c","providerOptions":{"anthropic":{"x":1,"cacheControl":{"type":"ephemeral"}},"bedrock":{"cachePoint":{"type":"default"}},"copilot":{"copilot_cache_control":{"type":"ephemeral"}},"openaiCompatible":{"cache_control":{"type":"ephemeral"}},"openrouter":{"cacheControl":{"type":"ephemeral"}}}}]},{"role":"user","content":"d","providerOptions":M}]`},
		{"anthropic", `[{"role":"system","content":"s1","providerOptions":M},{"role":"system","content":"s2","providerOptions":M},{"role":"system","content":"s3"},{"role":"user","content":[{"type":"text","text":"a"}]},{"role":"assistant","content":[{"type":"text","text":"b"},{"type":"text","text":"c","providerOptions":{"anthropic":{"x":1}}}],"providerOptions":M},{"role":"user","content":"d","providerOptions":M}]`},
	} {
		var msgs []ai.ModelMessage
		if err := json.Unmarshal([]byte(in), &msgs); err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(applyCaching(msgs, c.typ))
		m, _ := json.Marshal(mergeCacheProviderOptions(nil))
		want := strings.ReplaceAll(c.want, ":M", ":"+string(m))
		if string(got) != want {
			t.Errorf("%s:\n got %s\nwant %s", c.typ, got, want)
		}
	}
}

func TestPromptCacheSystem(t *testing.T) {
	texts := func(ms []ai.ModelMessage) []string {
		out := []string{}
		for _, m := range ms {
			if len(m.ProviderOptions) == 0 {
				t.Fatalf("unmarked system part %q", m.Content)
			}
			out = append(out, m.Content)
		}
		return out
	}
	for _, c := range []struct {
		prompt, typ string
		want        []string
	}{
		{"a\nSYSTEM INFO x\nb\nc", "anthropic", []string{"a\nSYSTEM INFO x", "b\nc"}},
		{"a\nSYSTEM INFO x\nb", "custom", []string{"a\nSYSTEM INFO x\nb"}},
		{"a\nSYSTEM INFO x", "anthropic", []string{"a\nSYSTEM INFO x"}},
		{"a\nSYSTEM INFO x\n\u3000\n", "bedrock", []string{"a\nSYSTEM INFO x"}},
		{"a\nSYSTEM INFO x\n\u0085", "anthropic", []string{"a\nSYSTEM INFO x", "\u0085"}},
		{"", "custom", []string{""}},
		{" ", "anthropic", []string{}},
	} {
		got := texts(buildSystemWithCacheControl(c.prompt, c.typ))
		if a, b := jsonStr(got), jsonStr(c.want); a != b {
			t.Errorf("%q/%s: got %s want %s", c.prompt, c.typ, a, b)
		}
	}
}

func jsonStr(v any) string { b, _ := json.Marshal(v); return string(b) }

// G7 step 4.2c: Node's systemWithCache bytes (JSON.stringify, its key order).
func TestSystemCacheBytes(t *testing.T) {
	t.Setenv("ALMA_NO_OPENAI_CACHE_CONTROL", "")
	got := string(turnprep.SystemCache("a <b> & c", "openai"))
	want := `[{"role":"system","content":"a <b> & c","providerOptions":{"anthropic":{"cacheControl":{"type":"ephemeral"}},"openrouter":{"cacheControl":{"type":"ephemeral"}},"bedrock":{"cachePoint":{"type":"default"}},"openaiCompatible":{"cache_control":{"type":"ephemeral"}},"copilot":{"copilot_cache_control":{"type":"ephemeral"}}}}]`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
