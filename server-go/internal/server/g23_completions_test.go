package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestG23CompletionsCaching(t *testing.T) {
	msgs := func() []ai.ModelMessage {
		var m []ai.ModelMessage
		raw := `[{"role":"system","content":"a"},{"role":"user","content":[{"type":"text","text":"u1"}]},{"role":"assistant","content":[{"type":"text","text":"x"},{"type":"text","text":"y"}]},{"role":"user","content":[{"type":"text","text":"u2"}]}]`
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	b, _ := json.Marshal(completionsApplyCaching(msgs(), "openai"))
	s := string(b)
	// The system message has no parts: marked at message level; the last
	// two others on their last part; the first user message left alone.
	if !strings.HasPrefix(s, `[{"role":"system","content":"a","providerOptions":{"anthropic":{"cacheControl":{"type":"ephemeral"}}`) ||
		!strings.Contains(s, `{"role":"user","content":[{"type":"text","text":"u1"}]}`) ||
		!strings.Contains(s, `{"type":"text","text":"x"},{"type":"text","text":"y","providerOptions":`) {
		t.Fatalf("openai: %s", s)
	}
	b, _ = json.Marshal(completionsApplyCaching(msgs(), "anthropic"))
	s = string(b)
	if strings.Contains(s, `"text":"y","providerOptions"`) || strings.Count(s, `"copilot":`) != 3 {
		t.Fatalf("anthropic: %s", s)
	}
}

func TestG23CompletionsChecks(t *testing.T) {
	for raw, want := range map[any]bool{nil: true, "": true, "not json": true, "null": true, `{"X-A":"b"}`: true,
		`[]`: false, `{"X A":"b"}`: false, `{"X-A":1}`: false, `{"__proto__":"x"}`: false, `{"X":"a\nb"}`: false, float64(1): false} {
		if got := customHeadersPortable(raw); got != want {
			t.Errorf("customHeadersPortable(%#v) = %v", raw, got)
		}
	}
	parse := func(raw string) any {
		v, err := jsonx.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	text := parse(`{"role":"user","parts":[{"type":"text","text":"hi"}],"content":""}`)
	if !uiMessagesAreText([]any{text}) {
		t.Error("text message")
	}
	for _, m := range []string{
		`{"role":"tool","parts":[]}`,
		`{"role":"user"}`,
		`{"role":"user","parts":[],"content":"x"}`,
		`{"role":"user","parts":[],"content":null}`,
		`{"role":"user","parts":[{"type":"file"}]}`,
		`{"role":"user","parts":[{"type":"text"}]}`,
		`[]`,
	} {
		if uiMessagesAreText([]any{text, parse(m)}) {
			t.Errorf("uiMessagesAreText(%s) = true", m)
		}
	}
}
