package turns

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

type fakeCopilot struct{ calls []string }

func (f *fakeCopilot) tok(id string) (any, error) {
	f.calls = append(f.calls, id)
	if id == "gone" {
		return nil, errors.New("Access token expired. Please re-authenticate.")
	}
	return jsonx.Parse([]byte(`{"token":"cp-` + id + `","expires_at":9999999999}`))
}
func (f *fakeCopilot) Token(context.Context, [][2]string) (any, error) { return f.tok("first") }
func (f *fakeCopilot) TokenForAccount(_ context.Context, id string, _ [][2]string) (any, error) {
	return f.tok(id)
}

func TestCopilotModelRequest(t *testing.T) {
	t.Setenv("ALMA_TEST_AUTH_BASE", "")
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	for _, c := range []struct {
		model, account, base, url, token, beta string
	}{
		{"gpt-4o", "", "", "https://api.githubcopilot.com/chat/completions", "Bearer cp-first", ""},
		{"gpt-5.2", "acct1", "", "https://api.githubcopilot.com/responses", "Bearer cp-acct1", ""},
		{"gpt-5-mini", "acct1", "", "https://api.githubcopilot.com/chat/completions", "Bearer cp-acct1", ""},
		{"claude-sonnet-4.5", "", "https://example.invalid/v1/", "https://example.invalid/v1/chat/completions", "Bearer cp-first", "interleaved-thinking-2025-05-14"},
	} {
		auth := &fakeCopilot{}
		var got *http.Request
		var body string
		fetch := func(r *http.Request) (*http.Response, error) {
			got = r
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			return nil, errB6Stop
		}
		m, err := typedModel(typedProvider{Type: "copilot", Copilot: auth, CopilotAccountID: c.account, BaseURL: c.base}, c.model, fetch, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
		if got == nil || got.URL.String() != c.url {
			t.Fatalf("%s: request %v", c.model, got)
		}
		h := got.Header
		if h.Get("Authorization") != c.token || h.Get("X-Initiator") != "user" || h.Get("Openai-Intent") != "conversation-edits" ||
			h.Get("Copilot-Integration-Id") != "vscode-chat" || h.Get("Copilot-Vision-Request") != "" || h.Get("Anthropic-Beta") != c.beta || h.Get("X-Api-Key") != "" {
			t.Fatalf("%s: headers %v", c.model, h)
		}
		if !strings.Contains(body, `"model":"`+c.model+`"`) {
			t.Fatalf("%s: body %s", c.model, body)
		}
	}

	// A token failure fails the request; no owner keeps the turn in Node.
	m, _ := typedModel(typedProvider{Type: "copilot", Copilot: &fakeCopilot{}, CopilotAccountID: "gone"}, "gpt-4o",
		func(*http.Request) (*http.Response, error) { t.Fatal("sent without a token"); return nil, nil }, nil)
	if _, err := m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt}); err == nil || !strings.Contains(err.Error(), "re-authenticate") {
		t.Fatalf("token failure: %v", err)
	}
	if _, err := typedModel(typedProvider{Type: "copilot"}, "gpt-4o", nil, nil); err == nil {
		t.Fatal("no owner: built a model")
	}
}

func TestCopilotRequestKind(t *testing.T) {
	for _, c := range []struct {
		url, body     string
		vision, agent bool
		model         string
	}{
		{"x/chat/completions", `{"model":"m","messages":[{"role":"user","content":[{"type":"image_url"}]}]}`, true, false, "m"},
		{"x/chat/completions", `{"messages":[{"role":"user","content":"a"},{"role":"tool","content":"b"}]}`, false, true, ""},
		{"x/chat/completions", `{"messages":[]}`, false, true, ""},
		{"x/responses", `{"input":[{"role":"user","content":[{"type":"input_image"}]}]}`, true, false, ""},
		{"x/responses", `{"input":[{"type":"function_call_output"}]}`, false, true, ""},
		// messages to a non-completions URL fall through to input.
		{"x/responses", `{"messages":[{"role":"user"}]}`, false, false, ""},
		{"x", `not json`, false, false, ""},
	} {
		v, a, m := copilotRequestKind(c.url, []byte(c.body))
		if v != c.vision || a != c.agent || m != c.model {
			t.Errorf("%s %s: vision %v agent %v model %q", c.url, c.body, v, a, m)
		}
	}
}
