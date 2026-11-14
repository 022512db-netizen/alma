package turns

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/claudesub"
)

type fakeClaudeSub struct {
	keys []string
}

func (f *fakeClaudeSub) TurnAccessToken(context.Context) (string, error) { return "oauth-tok", nil }
func (f *fakeClaudeSub) Cloak(body *jsjson.Object, model, key string, streaming bool) (*jsjson.Object, []claudesub.Header) {
	f.keys = append(f.keys, key)
	out := body.Clone()
	out.Set("system", []any{jsjson.Obj("type", "text", "text", "x-anthropic-billing-header: cc_version=1; cch=00000;")})
	return out, []claudesub.Header{{Name: "anthropic-beta", Value: "cloaked-" + model}, {Name: "x-app", Value: "cli"}}
}

func TestClaudeSubModelRequest(t *testing.T) {
	t.Setenv("ALMA_TEST_AUTH_BASE", "")
	auth := &fakeClaudeSub{}
	var got *http.Request
	var body string
	fetch := func(r *http.Request) (*http.Response, error) {
		got = r
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		return nil, errB6Stop
	}
	m, err := typedModel(typedProvider{Type: "claude-subscription", ClaudeSub: auth, SessionID: "t9"}, "claude-opus-5-5", fetch, nil)
	if err != nil {
		t.Fatal(err)
	}
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	_, _ = m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
	if got == nil || got.URL.String() != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("request %v", got)
	}
	if got.Header.Get("Authorization") != "Bearer oauth-tok" || got.Header.Get("X-Api-Key") != "" ||
		got.Header.Get("Anthropic-Beta") != "cloaked-claude-opus-5-5" || got.Header.Get("X-App") != "cli" {
		t.Fatalf("headers %v", got.Header)
	}
	if strings.Contains(body, "cch=00000") || !strings.Contains(body, "cch=") || !strings.Contains(body, `"stream":true`) {
		t.Fatalf("body %s", body)
	}
	if want := claudesub.SignCCH([]byte(strings.Replace(body, body[strings.Index(body, "cch=")+4:strings.Index(body, "cch=")+9], "00000", 1))); string(want) != body {
		t.Fatalf("cch not the signature of the sent bytes: %s", body)
	}
	if len(auth.keys) != 1 || auth.keys[0] != "thread-t9" {
		t.Fatalf("session keys %v", auth.keys)
	}

	// No Go owner: refused, so Node keeps the turn.
	if _, err := typedModel(typedProvider{Type: "claude-subscription"}, "claude-opus-5-5", fetch, nil); err == nil {
		t.Fatal("no owner: built a model")
	}
}

func TestClaudeSubTestBase(t *testing.T) {
	t.Setenv("ALMA_TEST_AUTH_BASE", "http://127.0.0.1:9/")
	var url string
	fetch := func(r *http.Request) (*http.Response, error) { url = r.URL.String(); return nil, errB6Stop }
	m, _ := typedModel(typedProvider{Type: "claude-subscription", ClaudeSub: &fakeClaudeSub{}}, "claude-x", fetch, nil)
	prompt := provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}}
	_, _ = m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
	if url != "http://127.0.0.1:9/api.anthropic.com/v1/messages" {
		t.Fatalf("url %s", url)
	}
}
