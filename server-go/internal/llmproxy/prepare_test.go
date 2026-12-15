package llmproxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// testdata/g271_prepare.json is Node's prepareProxyRequest (vitest, with
// resolveModelCapabilities mocked to maxOutputTokens 8192 and the provider
// resolve faked) for the request bodies in it; the openai version in its
// headers is the bundled one (SDKVersion).

type g271Linked struct {
	target string
	pass   []string
}

func (l g271Linked) TargetModelForLinkedProvider(string) string         { return l.target }
func (l g271Linked) PassthroughModelsForLinkedProvider(string) []string { return l.pass }

type g271Env struct {
	row     *jsonx.Object
	rowErr  error
	caps    *jsonx.Object
	capsOK  bool
	rt      Runtime
	rtOK    bool
	env     map[string]string
	linked  g271Linked
	noACP   bool
	logs    []string
	capsFor []string
}

func g271Obj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

func newG271Env(t *testing.T, base string) *g271Env {
	row := g271Obj(t, `{"id":"p1","name":"P","type":"custom","apiKey":"k-test","models":[],"availableModels":[]}`)
	row.Set("baseURL", base)
	return &g271Env{row: row, caps: g271Obj(t, `{"maxOutputTokens":8192}`), capsOK: true,
		rt: Runtime{NodeVersion: "v22.22.0", GOOS: "darwin", GOARCH: "arm64"}, rtOK: true}
}

func (e *g271Env) preparer() *Preparer {
	return &Preparer{
		Row: func(_ context.Context, id string) (*jsonx.Object, error) {
			if e.rowErr != nil {
				return nil, e.rowErr
			}
			return e.row, nil
		},
		Caps: func(_ context.Context, pid, model string) (*jsonx.Object, bool) {
			e.capsFor = append(e.capsFor, pid+"|"+model)
			return e.caps, e.capsOK
		},
		ACP: func() LinkedModels {
			if e.noACP {
				return nil
			}
			return e.linked
		},
		Runtime:   func() (Runtime, bool) { return e.rt, e.rtOK },
		LookupEnv: func(k string) (string, bool) { v, ok := e.env[k]; return v, ok },
		Logf:      func(f string, a ...any) { e.logs = append(e.logs, fmt.Sprintf(f, a...)) },
	}
}

// TestG271PrepareMirrorsNode: Go's answer is byte for byte Node's.
func TestG271PrepareMirrorsNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/g271_prepare.json")
	if err != nil {
		t.Fatal(err)
	}
	fx := g271Obj(t, string(raw))
	cases, _ := jsonx.AsObject(fx.Val("cases"))
	if cases.Len() != 6 {
		t.Fatalf("cases: %d", cases.Len())
	}
	for _, name := range cases.Keys() {
		c, _ := jsonx.AsObject(cases.Val(name))
		base := name[strings.IndexByte(name, ' ')+1:]
		e := newG271Env(t, base)
		e.rt = Runtime{NodeVersion: fx.Val("node").(string), GOOS: "darwin", GOARCH: "arm64"}
		s := &Service{Prepare: e.preparer()}
		body := jsonx.DeepClone(c.Val("body"))
		before := jsonx.MarshalString(body)
		got := s.prepareAnthropic(context.Background(), "p1", body)
		if got == nil {
			t.Errorf("%s: deferred; logs %q", name, e.logs)
			continue
		}
		if want := jsonx.MarshalString(c.Val("answer")); jsonx.MarshalString(got) != want {
			t.Errorf("%s:\n got %s\nwant %s", name, jsonx.MarshalString(got), want)
		}
		if jsonx.MarshalString(body) != before {
			t.Errorf("%s: the request body changed", name)
		}
	}
}

// TestG271PrepareAPITypeCache: the cache Go keeps decides the chat request,
// and a parked Node is not woken to learn it.
func TestG271PrepareAPITypeCache(t *testing.T) {
	e := newG271Env(t, "https://up.example.invalid/v1")
	b := &fakeBridge{}
	idle := true
	s := &Service{Bridge: b, Prepare: e.preparer(), NodeIdle: func() bool { return idle }}
	req := func() *jsonx.Object {
		return s.prepareAnthropic(context.Background(), "p1", g271Obj(t, `{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`))
	}
	if a := req(); a == nil || a.Val("cachedApiType") != nil || !a.Has("chat") {
		t.Fatalf("first: %v", a)
	}
	c := &conv{svc: s, ctx: context.Background()}
	plan := &anthropicPlan{baseURL: "https://up.example.invalid/v1", modelName: "m"}
	c.apiType(plan, "chat")
	if a := req(); a.Val("cachedApiType") != "chat" || !a.Has("chat") {
		t.Fatalf("chat: %v", a)
	}
	c.apiType(plan, "responses")
	c.apiType(plan, "chat") // chat never overwrites
	if a := req(); a.Val("cachedApiType") != "responses" || a.Has("chat") || !a.Has("responses") {
		t.Fatalf("responses: %v", a)
	}
	if len(b.apiType) != 0 || len(b.prepIn) != 0 {
		t.Fatalf("a parked Node was asked: %v %v", b.apiType, b.prepIn)
	}
	idle = false
	c.apiType(plan, "responses")
	if len(b.apiType) != 1 {
		t.Fatalf("an awake Node is told: %v", b.apiType)
	}
}

// TestG271PrepareReplies: the errors resolveProxyRoute answers itself.
func TestG271PrepareReplies(t *testing.T) {
	body := func() any {
		return g271Obj(t, `{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
	}
	e := newG271Env(t, "")
	s := &Service{Prepare: e.preparer()}
	check := func(name string, got *jsonx.Object, status float64, want string) {
		t.Helper()
		if got == nil || got.Val("kind") != "reply" || got.Val("status") != status || got.Val("body") != want {
			t.Errorf("%s: %v", name, got)
		}
	}
	check("no id", s.prepareAnthropic(context.Background(), "", body()), 400,
		`{"type":"error","error":{"type":"invalid_request_error","message":"Provider ID is required in the URL path."}}`)
	e.row = nil
	check("no row", s.prepareAnthropic(context.Background(), "gone", body()), 404,
		`{"type":"error","error":{"type":"invalid_request_error","message":"Provider not found: gone"}}`)
	e.row = g271Obj(t, `{"id":"p1","name":"Mine","type":"openai","apiKey":"","models":[]}`)
	check("no key", s.prepareAnthropic(context.Background(), "p1", body()), 401,
		`{"type":"error","error":{"type":"authentication_error","message":"Provider Mine has no API key configured."}}`)
}

// TestG271PrepareDefers: what Go's prepare leaves to Node's.
func TestG271PrepareDefers(t *testing.T) {
	const ok = `{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`
	for _, c := range []struct {
		name string
		id   string
		body string
		set  func(e *g271Env)
	}{
		{"plugin", "plugin:x", ok, nil},
		{"copilot", "p1", ok, func(e *g271Env) { e.row.Set("type", "copilot") }},
		{"row error", "p1", ok, func(e *g271Env) { e.rowErr = errors.New("db") }},
		{"node acp", "p1", ok, func(e *g271Env) { e.noACP = true }},
		{"runtime", "p1", ok, func(e *g271Env) { e.rtOK = false }},
		{"org", "p1", ok, func(e *g271Env) { e.env = map[string]string{"OPENAI_ORG_ID": ""} }},
		{"project", "p1", ok, func(e *g271Env) { e.env = map[string]string{"OPENAI_PROJECT_ID": "x"} }},
		{"caps", "p1", ok, func(e *g271Env) { e.capsOK = false }},
		{"caps odd", "p1", ok, func(e *g271Env) { e.caps.Set("maxOutputTokens", "100") }},
		{"key", "p1", ok, func(e *g271Env) { e.row.Set("apiKey", "k test") }},
		{"models", "p1", ok, func(e *g271Env) { e.row.Set("models", "m") }},
		{"base", "p1", ok, func(e *g271Env) { e.row.Set("baseURL", "https://Up.example.invalid/v1") }},
		{"base port", "p1", ok, func(e *g271Env) { e.row.Set("baseURL", "https://up.example.invalid:443/v1") }},
		{"base dots", "p1", ok, func(e *g271Env) { e.row.Set("baseURL", "https://up.example.invalid/a/../v1") }},
		{"base ipv4", "p1", ok, func(e *g271Env) { e.row.Set("baseURL", "http://127.1/v1") }},
		{"base query", "p1", ok, func(e *g271Env) { e.row.Set("baseURL", "https://up.example.invalid/v1?x=1") }},
		{"no model", "p1", `{"max_tokens":10,"messages":[]}`, nil},
		{"null opt", "p1", `{"model":"m","max_tokens":10,"messages":[],"temperature":null}`, nil},
		{"max_tokens", "p1", `{"model":"m","max_tokens":1.5,"messages":[]}`, nil},
		{"zero tokens", "p1", `{"model":"m","max_tokens":0,"messages":[]}`, nil},
		{"temp", "p1", `{"model":"m","max_tokens":1,"messages":[],"temperature":1.5}`, nil},
		{"role", "p1", `{"model":"m","max_tokens":1,"messages":[{"role":"bot","content":"x"}]}`, nil},
		{"block", "p1", `{"model":"m","max_tokens":1,"messages":[{"role":"user","content":[{"type":"video"}]}]}`, nil},
		{"media", "p1", `{"model":"m","max_tokens":1,"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/bmp","data":""}}]}]}`, nil},
		{"input", "p1", `{"model":"m","max_tokens":1,"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"b","input":"{}"}]}]}`, nil},
		{"proto", "p1", `{"model":"m","max_tokens":1,"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"b","input":{"__proto__":{}}}]}]}`, nil},
		{"null result", "p1", `{"model":"m","max_tokens":1,"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":[null]}]}]}`, nil},
		{"choice", "p1", `{"model":"m","max_tokens":1,"messages":[],"tool_choice":{"type":"none"}}`, nil},
		{"system", "p1", `{"model":"m","max_tokens":1,"messages":[],"system":[{"type":"image"}]}`, nil},
		{"metadata", "p1", `{"model":"m","max_tokens":1,"messages":[],"metadata":{"user_id":1}}`, nil},
		{"stream", "p1", `{"model":"m","max_tokens":1,"messages":[],"stream":"yes"}`, nil},
	} {
		e := newG271Env(t, "https://up.example.invalid/v1")
		if c.set != nil {
			c.set(e)
		}
		s := &Service{Prepare: e.preparer()}
		if got := s.prepareAnthropic(context.Background(), c.id, g271Obj(t, c.body)); got != nil {
			t.Errorf("%s: Go answered %v", c.name, got)
		}
	}

	t.Setenv("ALMA_NODE_PROXY_PREPARE", "1")
	e := newG271Env(t, "https://up.example.invalid/v1")
	s := &Service{Prepare: e.preparer()}
	if got := s.prepareAnthropic(context.Background(), "p1", g271Obj(t, ok)); got != nil {
		t.Errorf("kill switch: Go answered %v", got)
	}
}

// TestG271PrepareModel: resolveProxyRoute's model choice.
func TestG271PrepareModel(t *testing.T) {
	for _, c := range []struct {
		name, body string
		target     string
		pass       []string
		models     string
		want       string
		log        string
	}{
		{"request", `"model":"m1",`, "", nil, `[]`, "m1", "[Anthropic API] Model for ACP session request: m1 -> m1"},
		{"blank request", `"model":" ",`, "", nil, `["e1"]`, " ", "[Anthropic API] Using request model:  "},
		{"acp target", `"model":"claude-x",`, "t1", nil, `["e1"]`, "t1", "[Anthropic API] Model for ACP session request: claude-x -> t1"},
		{"acp known", `"model":" e1[1m] ",`, "t1", nil, `["e1"]`, "e1", "[Anthropic API] Model for ACP session request:  e1[1m]  -> e1"},
		{"acp pass", `"model":"p2",`, "t1", []string{"p2"}, `[]`, "p2", "[Anthropic API] Model for ACP session request: p2 -> p2"},
		{"first enabled", ``, "", nil, `["e1","e2"]`, "e1", "[Anthropic API] No model specified, using first enabled model: e1"},
	} {
		e := newG271Env(t, "https://up.example.invalid/v1")
		e.linked = g271Linked{target: c.target, pass: c.pass}
		e.row.Set("models", g271Obj(t, `{"m":`+c.models+`}`).Val("m"))
		s := &Service{Prepare: e.preparer()}
		got := s.prepareAnthropic(context.Background(), "p1", g271Obj(t, `{`+c.body+`"max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`))
		if got == nil || got.Val("model") != c.want {
			t.Errorf("%s: %v", c.name, got)
			continue
		}
		if e.logs[0] != c.log || e.capsFor[0] != "p1|"+c.want {
			t.Errorf("%s: logs %q caps %q", c.name, e.logs, e.capsFor)
		}
	}
}

func TestG271BaseURLs(t *testing.T) {
	for typ, want := range map[string]string{
		"openai": "https://api.openai.com/v1", "openrouter": "https://openrouter.ai/api/v1",
		"deepseek": "https://api.deepseek.com", "moonshot": "https://api.moonshot.cn/v1",
		"volcengine": "https://ark.cn-beijing.volces.com/api/v3", "zai-coding-plan": "https://api.z.ai/api/coding/paas/v4",
		"kimi-coding-plan": "https://api.kimi.com/coding/v1", "ollama": "http://localhost:11434/v1",
		"custom": "", "azure": "", "cloudflare-ai-gateway": "", "anthropic": "https://api.openai.com/v1",
		"aihubmix": "https://api.inferera.com/v1",
	} {
		if got, ok := proxyBaseURL(typ, nil); !ok || got != want {
			t.Errorf("%s: %q", typ, got)
		}
	}
	for in, want := range map[string]string{
		"https://aihubmix.com/v1/": "https://api.inferera.com/v1", " https://x.example.invalid/v1// ": "https://x.example.invalid/v1",
	} {
		if got, _ := proxyBaseURL("aihubmix", in); got != want {
			t.Errorf("aihubmix %q: %q", in, got)
		}
	}
	if got, _ := proxyBaseURL("openai", "https://o.example.invalid"); got != "https://o.example.invalid" {
		t.Errorf("own base: %q", got)
	}
	if _, ok := proxyBaseURL("google", nil); ok {
		t.Errorf("google: not deferred")
	}
	if got, ok := proxyBaseURL("copilot", nil); !ok || got != "https://api.githubcopilot.com" {
		t.Errorf("copilot: %q %v", got, ok)
	}
	// An empty custom base is the SDK's default.
	chat, ok := sdkChatUpstream("", "k", nil, jsonx.NewObject(), Runtime{"v22.1.0", "linux", "amd64"}, 600000)
	if ok || chat != nil {
		t.Errorf("empty base: %v", chat)
	}
	for _, b := range []string{"https://up.example.invalid", "http://10.0.0.1:11434/v1", "https://a-b.example.invalid/x_y/~z/"} {
		if !simpleBaseURL(b) {
			t.Errorf("simple %q", b)
		}
	}
}

func TestG271Runtime(t *testing.T) {
	rt, ok := ParseRuntime([]byte("alma-server 0.4.1\nnode v22.23.4\nabi 127\nplatform windows/amd64\n"))
	if !ok || rt != (Runtime{"v22.23.4", "windows", "amd64"}) {
		t.Fatalf("%v %v", rt, ok)
	}
	if o, a, _ := sdkPlatform(rt); o != "Windows" || a != "x64" {
		t.Fatalf("%s %s", o, a)
	}
	for _, s := range []string{"", "node v22\nplatform linux/amd64", "node v22.1.0\nplatform plan9/amd64", "node v22.1.0\nplatform linux/386"} {
		if _, ok := ParseRuntime([]byte(s)); ok {
			t.Errorf("%q parsed", s)
		}
	}
}

// TestG271SDKVersion: SDKVersion is the openai the sidecar bundles.
func TestG271SDKVersion(t *testing.T) {
	b, err := os.ReadFile("../../../pnpm-lock.yaml")
	if err != nil {
		t.Skip("no pnpm-lock.yaml beside server-go")
	}
	if !bytes.Contains(b, []byte("\n  openai@"+SDKVersion+":")) && !bytes.Contains(b, []byte("\n  openai@"+SDKVersion+"(")) {
		t.Fatalf("pnpm-lock.yaml has no openai@%s", SDKVersion)
	}
}

// TestG271RouteServesWithoutNode: a request on the route is prepared in
// Go; Node's prepare is never asked.
func TestG271RouteServesWithoutNode(t *testing.T) {
	b := &fakeBridge{}
	f := &fakeFetch{}
	f.bare = append(f.bare, jsonReply(200, `{"id":"c1","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`))
	s, _ := newSvc(b, f)
	e := newG271Env(t, "https://up.example.invalid/v1")
	s.Prepare = e.preparer()
	s.NodeIdle = func() bool { return true }
	w, err := serve(t, s, "/anthropic-proxy/p1/v1/messages", `{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
	if err != nil || w.Code != 200 || !strings.Contains(w.Body.String(), `"text":"hello"`) {
		t.Fatalf("%v %d %s", err, w.Code, w.Body.String())
	}
	if len(b.prepIn) != 0 || len(b.apiType) != 0 {
		t.Fatalf("Node asked: %v %v", b.prepIn, b.apiType)
	}
	if len(f.sent) != 1 || f.sent[0].URL != "https://up.example.invalid/v1/chat/completions" {
		t.Fatalf("upstream: %+v", f.sent)
	}
}

// TestAnthropicMidConversationSystemMessages verifies that role: "system"
// messages inside messages[] (Anthropic beta mid-conversation-system-2026-04-07)
// are accepted and converted identically to Node for both Chat Completions and
// Responses API without deferring to Node.
func TestAnthropicMidConversationSystemMessages(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantChat  string
		wantResp  string
		wantInstr any
	}{
		{
			name: "claude code turn 1 trailing system string",
			body: `{"model":"m","max_tokens":100,"system":"Top system","messages":[` +
				`{"role":"user","content":"hello"},` +
				`{"role":"system","content":"<system-reminder>mode: plan</system-reminder>","clear_at":"next_user_message"}` +
				`]}`,
			wantChat:  `[{"role":"system","content":"Top system"},{"role":"user","content":"hello"},{"role":"system","content":"<system-reminder>mode: plan</system-reminder>"}]`,
			wantResp:  `[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]},{"type":"message","role":"system","content":[{"type":"input_text","text":"<system-reminder>mode: plan</system-reminder>"}]}]`,
			wantInstr: "Top system",
		},
		{
			name: "mid-conversation system block array with cache_control and empty effort-only message",
			body: `{"model":"m","max_tokens":100,"messages":[` +
				`{"role":"user","content":"first"},` +
				`{"role":"system","content":[{"type":"text","text":"line 1","cache_control":{"type":"ephemeral"}},{"type":"text","text":"   "},{"type":"text","text":"line 2"}]},` +
				`{"role":"system","content":[],"output_config":{"effort":"high"}},` +
				`{"role":"assistant","content":"ok"},` +
				`{"role":"user","content":"second"}` +
				`]}`,
			wantChat:  `[{"role":"user","content":"first"},{"role":"system","content":"line 1\nline 2"},{"role":"assistant","content":"ok"},{"role":"user","content":"second"}]`,
			wantResp:  `[{"type":"message","role":"user","content":[{"type":"input_text","text":"first"}]},{"type":"message","role":"system","content":[{"type":"input_text","text":"line 1\nline 2"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"second"}]}]`,
			wantInstr: nil,
		},
		{
			name: "leading and consecutive system messages merge",
			body: `{"model":"m","max_tokens":100,"system":[{"type":"text","text":"Top"}],"messages":[` +
				`{"role":"system","content":"Lead 1"},` +
				`{"role":"user","content":"hi"},` +
				`{"role":"system","content":"Mid 1"},` +
				`{"role":"system","content":[{"type":"text","text":"Mid 2"}]},` +
				`{"role":"assistant","content":"bye"}` +
				`]}`,
			wantChat:  `[{"role":"system","content":"Top\n\nLead 1"},{"role":"user","content":"hi"},{"role":"system","content":"Mid 1\n\nMid 2"},{"role":"assistant","content":"bye"}]`,
			wantResp:  `[{"type":"message","role":"system","content":[{"type":"input_text","text":"Lead 1"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},{"type":"message","role":"system","content":[{"type":"input_text","text":"Mid 1\n\nMid 2"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"bye"}]}]`,
			wantInstr: "Top",
		},
		{
			name: "system between tool_use and tool_result preserves tool adjacency",
			body: `{"model":"m","max_tokens":100,"messages":[` +
				`{"role":"user","content":"run tool"},` +
				`{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"Read","input":{"path":"/a"}}]},` +
				`{"role":"system","content":"keep concise"},` +
				`{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"file contents"}]},` +
				`{"role":"assistant","content":"done"}` +
				`]}`,
			wantChat:  `[{"role":"user","content":"run tool"},{"role":"assistant","content":" ","tool_calls":[{"id":"call_1","type":"function","function":{"name":"Read","arguments":"{\"path\":\"/a\"}"}}]},{"role":"tool","tool_call_id":"call_1","content":"file contents"},{"role":"system","content":"keep concise"},{"role":"assistant","content":"done"}]`,
			wantResp:  `[{"type":"message","role":"user","content":[{"type":"input_text","text":"run tool"}]},{"type":"function_call","call_id":"call_1","name":"Read","arguments":"{\"path\":\"/a\"}"},{"type":"function_call_output","call_id":"call_1","output":"file contents"},{"type":"message","role":"system","content":[{"type":"input_text","text":"keep concise"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}]`,
			wantInstr: nil,
		},
		{
			name: "assistant prefill after mid-conversation system and whitespace-only system skipped",
			body: `{"model":"m","max_tokens":100,"system":"Base","messages":[` +
				`{"role":"user","content":"return json"},` +
				`{"role":"system","content":"   \n\t "},` +
				`{"role":"system","content":"strict schema"},` +
				`{"role":"assistant","content":"{"}` +
				`]}`,
			wantChat:  `[{"role":"system","content":"Base\n\nIMPORTANT: Your response must start with \"{\" and be valid JSON."},{"role":"user","content":"return json"},{"role":"system","content":"strict schema"}]`,
			wantResp:  `[{"type":"message","role":"user","content":[{"type":"input_text","text":"return json"}]},{"type":"message","role":"system","content":[{"type":"input_text","text":"strict schema"}]}]`,
			wantInstr: "Base\n\nIMPORTANT: Your response must start with \"{\" and be valid JSON.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newG271Env(t, "https://up.example.invalid/v1")
			s := &Service{Prepare: e.preparer()}
			got := s.prepareAnthropic(context.Background(), "p1", g271Obj(t, tc.body))
			if got == nil {
				t.Fatalf("deferred to Node; logs %q", e.logs)
			}
			if got.Val("kind") != "go" {
				t.Fatalf("unexpected kind: %s", jsonx.MarshalString(got))
			}
			chat, _ := jsonx.AsObject(got.Val("chat"))
			chatBody := g271Obj(t, chat.Val("body").(string))
			if gotMsgs := jsonx.MarshalString(chatBody.Val("messages")); gotMsgs != tc.wantChat {
				t.Errorf("chat messages:\n got %s\nwant %s", gotMsgs, tc.wantChat)
			}
			resp, _ := jsonx.AsObject(got.Val("responses"))
			respBody := g271Obj(t, resp.Val("body").(string))
			if gotInput := jsonx.MarshalString(respBody.Val("input")); gotInput != tc.wantResp {
				t.Errorf("responses input:\n got %s\nwant %s", gotInput, tc.wantResp)
			}
			if respBody.Val("instructions") != tc.wantInstr {
				t.Errorf("responses instructions: got %#v want %#v", respBody.Val("instructions"), tc.wantInstr)
			}
		})
	}
}
