package llmproxy

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// fakeCopilot is copilot.Service's token exchange, faked.
type fakeCopilot struct {
	calls []string
	tok   any
	err   error
}

func (f *fakeCopilot) TokenForAccount(_ context.Context, id string, _ [][2]string) (any, error) {
	f.calls = append(f.calls, "account "+id)
	return f.tok, f.err
}

func (f *fakeCopilot) Token(context.Context, [][2]string) (any, error) {
	f.calls = append(f.calls, "first")
	return f.tok, f.err
}

func g276Env(t *testing.T, f *fakeCopilot) (*g271Env, *Preparer) {
	t.Helper()
	e := newG271Env(t, "")
	e.row.Set("type", "copilot")
	e.row.Set("apiKey", "")
	e.row.Set("copilotAccountId", "acc1")
	p := e.preparer()
	p.Copilot = func() CopilotTokens { return f }
	return e, p
}

// TestG276CopilotMirrorsNode: a Copilot provider's proxy request is
// prepared in Go with the account's token and the Copilot headers, as
// Node's prepare answers it (testdata/g276_prepare.json: Node's
// prepareProxyRequest for the g271/g272 "full" bodies; the openai version
// in its headers is the bundled one, SDKVersion).
func TestG276CopilotMirrorsNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/g276_prepare.json")
	if err != nil {
		t.Fatal(err)
	}
	fx := g271Obj(t, string(raw))
	cases, _ := jsonx.AsObject(fx.Val("cases"))
	body := func(file string) any {
		raw, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		all, _ := jsonx.AsObject(g271Obj(t, string(raw)).Val("cases"))
		c, _ := jsonx.AsObject(all.Val("full https://up.example.invalid/v1"))
		return jsonx.DeepClone(c.Val("body"))
	}
	f := &fakeCopilot{tok: g271Obj(t, `{"token":"tok-test","expires_at":4102444800}`)}
	rt := Runtime{NodeVersion: fx.Val("node").(string), GOOS: "darwin", GOARCH: "arm64"}

	e, p := g276Env(t, f)
	e.rt = rt
	got := (&Service{Prepare: p}).prepareAnthropic(context.Background(), "p1", body("g271_prepare.json"))
	want, _ := jsonx.AsObject(cases.Val("anthropic"))
	if got == nil {
		t.Fatalf("anthropic deferred; logs %q", e.logs)
	}
	if g, w := jsonx.MarshalString(got), jsonx.MarshalString(want.Val("answer")); g != w {
		t.Errorf("anthropic: %s", g276Diff(g, w))
	}

	e, p = g276Env(t, f)
	e.rt = rt
	got = g272Prep(t, &Service{Prepare: p}, body("g272_prepare.json"))
	if got == nil {
		t.Fatalf("responses deferred; logs %q", e.logs)
	}
	want, _ = jsonx.AsObject(cases.Val("responses"))
	wa, _ := jsonx.AsObject(want.Val("answer"))
	for _, k := range wa.Keys() {
		if g, w := jsonx.MarshalString(got.Val(k)), jsonx.MarshalString(wa.Val(k)); g != w {
			t.Errorf("responses %s: %s", k, g276Diff(g, w))
		}
	}
	// The request's own Authorization (k-test) gives way to the token.
	if strings.Contains(jsonx.MarshalString(got.Val("chat")), "Bearer k-test") {
		t.Error("responses kept the caller's key")
	}
	if strings.Join(f.calls, ",") != "account acc1,account acc1" {
		t.Errorf("calls %q", f.calls)
	}
}

// TestG276CopilotEdges: the first account without an id, the exchange's
// 500, a missing token's 401, and the cases left to Node.
func TestG276CopilotEdges(t *testing.T) {
	ctx := context.Background()
	req := func() any {
		return g271Obj(t, `{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
	}
	resp := func() any { return g271Obj(t, `{"model":"m","input":"hi"}`) }

	f := &fakeCopilot{tok: g271Obj(t, `{"token":"tok-test"}`)}
	e, p := g276Env(t, f)
	e.row.Set("copilotAccountId", nil)
	if got := (&Service{Prepare: p}).prepareAnthropic(ctx, "p1", req()); got == nil || got.Val("kind") != "go" || strings.Join(f.calls, ",") != "first" {
		t.Fatalf("no account id: %v %q", got, f.calls)
	}

	f = &fakeCopilot{err: errors.New("Access token expired. Please re-authenticate.")}
	_, p = g276Env(t, f)
	got := (&Service{Prepare: p}).prepareAnthropic(ctx, "p1", req())
	if want := `{"kind":"reply","status":500,"body":"{\"type\":\"error\",\"error\":{\"type\":\"api_error\",\"message\":\"Access token expired. Please re-authenticate.\"}}"}`; jsonx.MarshalString(got) != want {
		t.Errorf("anthropic 500: %s", jsonx.MarshalString(got))
	}
	got = (&Service{Prepare: p}).prepareResponses(ctx, "p1", "Bearer k-test", true, resp())
	if want := `{"kind":"reply","status":500,"body":"{\"error\":{\"message\":\"Access token expired. Please re-authenticate.\",\"type\":\"internal_server_error\",\"code\":\"server_error\"}}"}`; jsonx.MarshalString(got) != want {
		t.Errorf("responses 500: %s", jsonx.MarshalString(got))
	}

	f = &fakeCopilot{tok: g271Obj(t, `{}`)}
	_, p = g276Env(t, f)
	if got := (&Service{Prepare: p}).prepareAnthropic(ctx, "p1", req()); got == nil || got.Val("status") != 401.0 {
		t.Errorf("no token: %v", got)
	}

	for name, set := range map[string]func(p *Preparer){
		"no service":    func(p *Preparer) { p.Copilot = nil },
		"service nil":   func(p *Preparer) { p.Copilot = func() CopilotTokens { return nil } },
		"token number":  func(*Preparer) { f.tok = g271Obj(t, `{"token":5}`) },
		"no token body": func(*Preparer) { f.tok = nil },
		"kill switch":   func(*Preparer) { t.Setenv("ALMA_NODE_PROXY_COPILOT", "1") },
	} {
		f = &fakeCopilot{tok: g271Obj(t, `{"token":"tok-test"}`)}
		_, p := g276Env(t, f)
		set(p)
		if got := (&Service{Prepare: p}).prepareAnthropic(ctx, "p1", req()); got != nil {
			t.Errorf("%s: served %s", name, jsonx.MarshalString(got))
		}
	}
}

// g276Diff is where got and want part, with a little of each around it.
func g276Diff(got, want string) string {
	i := 0
	for i < len(got) && i < len(want) && got[i] == want[i] {
		i++
	}
	from := max(0, i-60)
	return "at " + strconv.Itoa(i) + ": got ..." + got[from:min(len(got), i+60)] + " | want ..." + want[from:min(len(want), i+60)]
}
