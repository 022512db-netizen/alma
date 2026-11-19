package turns

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
)

func TestInjectThoughtSignaturesForGemini(t *testing.T) {
	var msgs []ai.ModelMessage
	in := `[
		{"role":"system","content":"sys"},
		{"role":"user","content":"plain"},
		{"role":"user","content":[{"type":"text","text":"a"},{"type":"file","data":"AAAA","mediaType":"image/png"}]},
		{"role":"assistant","content":[{"type":"text","text":"b","providerOptions":{"google":{"thoughtSignature":"real"}}},{"type":"text","text":"c","providerOptions":{"anthropic":{"x":1},"google":{"y":2}}},{"type":"reasoning","text":"r"}]},
		{"role":"tool","content":[{"type":"tool-result","toolCallId":"t","toolName":"x","output":{"type":"text","value":"v"}}]}
	]`
	if err := json.Unmarshal([]byte(in), &msgs); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(injectThoughtSignaturesForGemini(msgs))
	got := string(b)
	if n := strings.Count(got, dummyThoughtSignature); n != 3 {
		t.Fatalf("%d signatures, want 3: %s", n, got)
	}
	for _, want := range []string{`"thoughtSignature":"real"`, `"anthropic":{"x":1}`, `"y":2`, `"content":"plain"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestThoughtSignaturesChildEnv(t *testing.T) {
	if env := ThoughtSignaturesChildEnv([]string{ThoughtSignaturesEnv + "=0"}); len(env) != 1 || env[0] != ThoughtSignaturesEnv+"=1" {
		t.Fatalf("env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_THOUGHT_SIGNATURES", "1")
	if env := ThoughtSignaturesChildEnv(nil); len(env) != 0 {
		t.Fatalf("kill switch env %v", env)
	}
}
