package acp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// agyInit is an initialize answer offering resume and the system prompt append.
func agyInit(appendOK bool) *jsjson.Object {
	caps := jsjson.Obj("loadSession", true, "sessionCapabilities", jsjson.Obj("resume", jsjson.NewObject()))
	if appendOK {
		caps.Set("_meta", jsjson.Obj("antigravity", jsjson.Obj("systemPrompt", jsjson.Obj("append", true))))
	}
	return jsjson.Obj("protocolVersion", 1, "agentCapabilities", caps, "authMethods", []any{})
}

func agyModel(t *testing.T, a *fakeAgent, s Settings) *Model {
	t.Helper()
	s.Command, s.Spawn, s.PersistSession = "agy", a.spawn(t), true
	if s.Session == nil {
		s.Session = jsjson.Obj("cwd", "/work", "mcpServers", []any{jsjson.Obj("name", "alma")})
	}
	return NewModel("", "", s)
}

func sysTurn(system string, history ...provider.Message) provider.Prompt {
	p := provider.Prompt{{Role: provider.RoleSystem, System: system}}
	return append(p, history...)
}

func userMsg(s string) provider.Message {
	return provider.Message{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: s}}}
}

func streamTurn(t *testing.T, m *Model, prompt provider.Prompt) {
	t.Helper()
	res, err := m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
	if err != nil {
		t.Fatal(err)
	}
	collect(t, res)
}

func lastPrompt(a *fakeAgent) string {
	p, _ := mustGet(a.params(MethodSessionPrompt), "prompt").([]any)
	return jsjson.MarshalString(p)
}

func countMethod(a *fakeAgent, method string) int {
	n := 0
	for _, m := range a.methods() {
		if m == method {
			n++
		}
	}
	return n
}

func TestSplitLeadingSystem(t *testing.T) {
	prompt := provider.Prompt{
		{Role: provider.RoleSystem, System: "You are Alma."},
		{Role: provider.RoleSystem, System: "Skills: none."},
		userMsg("hi"),
		{Role: provider.RoleSystem, System: "legacy"},
	}
	system, rest := SplitLeadingSystem(prompt)
	if system != "You are Alma.\n\nSkills: none." || len(rest) != 2 || rest[1].System != "legacy" {
		t.Fatalf("system %q rest %d", system, len(rest))
	}
	if system, rest := SplitLeadingSystem(provider.Prompt{userMsg("x")}); system != "" || len(rest) != 1 {
		t.Fatalf("no system: %q %d", system, len(rest))
	}
}

func TestWithSystemPromptAppendKeepsMeta(t *testing.T) {
	base := jsjson.Obj("x", 1, "antigravity", jsjson.Obj("eagerMcpServers", []any{"a"}))
	got := jsjson.MarshalString(WithSystemPromptAppend(base, "P"))
	if got != `{"x":1,"antigravity":{"eagerMcpServers":["a"],"systemPrompt":{"append":"P"}}}` {
		t.Fatalf("meta %s", got)
	}
	if jsjson.MarshalString(base) != `{"x":1,"antigravity":{"eagerMcpServers":["a"]}}` {
		t.Fatalf("base changed: %s", jsjson.MarshalString(base))
	}
	if got := jsjson.MarshalString(WithSystemPromptAppend(nil, "P")); got != `{"antigravity":{"systemPrompt":{"append":"P"}}}` {
		t.Fatalf("meta %s", got)
	}
	if !AgentTakesSystemPromptAppend(agyInit(true)) || AgentTakesSystemPromptAppend(agyInit(false)) {
		t.Fatal("capability")
	}
}

func TestSystemPromptAppendOnSessionNew(t *testing.T) {
	a := newFakeAgent()
	a.initResult = agyInit(true)
	m := agyModel(t, a, Settings{SystemPromptAppend: true})
	defer m.ForceCleanup()
	streamTurn(t, m, sysTurn("You are Alma.", userMsg("earlier"),
		provider.Message{Role: provider.RoleAssistant, Content: []provider.Part{{Type: provider.PartText, Text: "reply"}}}, userMsg("hi")))
	if got := jsjson.MarshalString(a.params(MethodSessionNew)); got != `{"cwd":"/work","mcpServers":[{"name":"alma"}],"_meta":{"antigravity":{"systemPrompt":{"append":"You are Alma."}}}}` {
		t.Fatalf("session/new %s", got)
	}
	if got := lastPrompt(a); got != `[{"type":"text","text":"earlier"},{"type":"text","text":"Assistant: reply"},{"type":"text","text":"hi"}]` {
		t.Fatalf("prompt %s", got)
	}
	streamTurn(t, m, sysTurn("You are Alma.", userMsg("again")))
	if got := lastPrompt(a); got != `[{"type":"text","text":"again"}]` {
		t.Fatalf("prompt %s", got)
	}
	if n := countMethod(a, MethodSessionResume); n != 0 {
		t.Fatalf("%d resumes", n)
	}
}

func TestSystemPromptAppendResumesOpenSession(t *testing.T) {
	a := newFakeAgent()
	a.initResult = agyInit(true)
	m := agyModel(t, a, Settings{SystemPromptAppend: true})
	defer m.ForceCleanup()
	if _, err := m.InitSession(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if p := a.params(MethodSessionNew); p.Has("_meta") {
		t.Fatalf("session/new %s", jsjson.MarshalString(p))
	}
	streamTurn(t, m, sysTurn("You are Alma.", userMsg("hi")))
	if got := jsjson.MarshalString(a.params(MethodSessionResume)); got != `{"sessionId":"sess-1","cwd":"/work","mcpServers":[{"name":"alma"}],"_meta":{"antigravity":{"systemPrompt":{"append":"You are Alma."}}}}` {
		t.Fatalf("session/resume %s", got)
	}
	if got := lastPrompt(a); got != `[{"type":"text","text":"hi"}]` {
		t.Fatalf("prompt %s", got)
	}
}

func TestSystemPromptAppendResendInterval(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	sysNow = func() time.Time { return now }
	defer func() { sysNow = time.Now }()
	a := newFakeAgent()
	a.initResult = agyInit(true)
	m := agyModel(t, a, Settings{SystemPromptAppend: true})
	defer m.ForceCleanup()
	streamTurn(t, m, sysTurn("Date: Monday.", userMsg("one")))
	now = now.Add(time.Minute)
	streamTurn(t, m, sysTurn("Date: Tuesday.", userMsg("two")))
	if n := countMethod(a, MethodSessionResume); n != 0 {
		t.Fatalf("%d resumes inside the interval", n)
	}
	now = now.Add(SystemPromptResendInterval)
	streamTurn(t, m, sysTurn("Date: Tuesday.", userMsg("three")))
	if n := countMethod(a, MethodSessionResume); n != 1 {
		t.Fatalf("%d resumes", n)
	}
	if got := jsjson.MarshalString(mustGet(a.params(MethodSessionResume), "_meta")); got != `{"antigravity":{"systemPrompt":{"append":"Date: Tuesday."}}}` {
		t.Fatalf("resume _meta %s", got)
	}
	if got := lastPrompt(a); got != `[{"type":"text","text":"three"}]` {
		t.Fatalf("prompt %s", got)
	}
}

func TestSystemPromptAppendOnReapedResume(t *testing.T) {
	a := newFakeAgent()
	a.initResult = agyInit(true)
	m := agyModel(t, a, Settings{SystemPromptAppend: true, ResumeSessionID: "old"})
	defer m.ForceCleanup()
	streamTurn(t, m, sysTurn("You are Alma.", userMsg("hi")))
	if got := strings.Join(a.methods(), ","); got != "initialize,session/resume,session/prompt" {
		t.Fatalf("methods %s", got)
	}
	if got := jsjson.MarshalString(mustGet(a.params(MethodSessionResume), "_meta")); got != `{"antigravity":{"systemPrompt":{"append":"You are Alma."}}}` {
		t.Fatalf("resume _meta %s", got)
	}
	if got := lastPrompt(a); got != `[{"type":"text","text":"hi"}]` {
		t.Fatalf("prompt %s", got)
	}
}

func TestSystemPromptInlineWithoutCapability(t *testing.T) {
	for _, tc := range []struct {
		name     string
		appendOK bool
		setting  bool
	}{{"agent lacks it", false, true}, {"not agy", true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			a := newFakeAgent()
			a.initResult = agyInit(tc.appendOK)
			m := agyModel(t, a, Settings{SystemPromptAppend: tc.setting})
			defer m.ForceCleanup()
			streamTurn(t, m, sysTurn("You are Alma.", userMsg("hi")))
			if p := a.params(MethodSessionNew); p.Has("_meta") {
				t.Fatalf("session/new %s", jsjson.MarshalString(p))
			}
			if got := lastPrompt(a); got != `[{"type":"text","text":"System: You are Alma. "},{"type":"text","text":"hi"}]` {
				t.Fatalf("prompt %s", got)
			}
		})
	}
}

func TestSystemPromptInlineWhenResumeFails(t *testing.T) {
	a := newFakeAgent()
	a.initResult = agyInit(true)
	a.onLoad = func(a *fakeAgent, method string, p *jsjson.Object) (any, error) {
		return nil, errors.New("no")
	}
	m := agyModel(t, a, Settings{SystemPromptAppend: true})
	defer m.ForceCleanup()
	if _, err := m.InitSession(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	streamTurn(t, m, sysTurn("You are Alma.", userMsg("hi")))
	if n := countMethod(a, MethodSessionResume); n != 1 {
		t.Fatalf("%d resumes", n)
	}
	if got := lastPrompt(a); got != `[{"type":"text","text":"System: You are Alma. "},{"type":"text","text":"hi"}]` {
		t.Fatalf("prompt %s", got)
	}
}

// agentInit is an initialize answer offering resume, named name, with ACP's
// systemPrompt when std.
func agentInit(name string, std bool) *jsjson.Object {
	sc := jsjson.Obj("resume", jsjson.NewObject())
	if std {
		sc.Set("systemPrompt", jsjson.NewObject())
	}
	return jsjson.Obj("protocolVersion", 1, "agentCapabilities", jsjson.Obj("loadSession", true, "sessionCapabilities", sc),
		"agentInfo", jsjson.Obj("name", name, "version", "1.0.0"), "authMethods", []any{})
}

func TestAgentSystemPromptChannel(t *testing.T) {
	for _, tc := range []struct {
		init *jsjson.Object
		want SystemPromptChannel
	}{
		{agentInit("@agentclientprotocol/codex-acp", true), SystemPromptACP},
		{agentInit("@agentclientprotocol/claude-agent-acp", true), SystemPromptACP},
		{agyInit(true), SystemPromptAgy},
		{agentInit("acp-extension-claude", false), SystemPromptClaude},
		{agentInit("gemini-cli", false), ""},
		{agyInit(false), ""},
		{jsjson.NewObject(), ""},
	} {
		if got := AgentSystemPromptChannel(tc.init); got != tc.want {
			t.Errorf("%s: %q, want %q", jsjson.MarshalString(tc.init), got, tc.want)
		}
	}
}

// codex-acp titles a session from its first message: with the system prompt
// as ACP's systemPrompt, that is the user's, not "System: You are running
// inside Alma…" (every Alma session read "Alma persona and behavior rules"
// in the Codex app, X: @yuhaijun).
func TestSystemPromptACPOnSessionNew(t *testing.T) {
	a := newFakeAgent()
	a.initResult = agentInit("@agentclientprotocol/codex-acp", true)
	m := agyModel(t, a, Settings{SystemPromptAppend: true})
	defer m.ForceCleanup()
	streamTurn(t, m, sysTurn("You are running inside Alma.", userMsg("fix the build")))
	if got := jsjson.MarshalString(a.params(MethodSessionNew)); got != `{"cwd":"/work","mcpServers":[{"name":"alma"}],"systemPrompt":{"mode":"append","content":[{"type":"text","text":"You are running inside Alma."}]}}` {
		t.Fatalf("session/new %s", got)
	}
	if got := lastPrompt(a); got != `[{"type":"text","text":"fix the build"}]` {
		t.Fatalf("prompt %s", got)
	}
	streamTurn(t, m, sysTurn("You are running inside Alma.", userMsg("again")))
	if n := countMethod(a, MethodSessionResume); n != 0 {
		t.Fatalf("%d resumes", n)
	}
}

func TestSystemPromptACPResumes(t *testing.T) {
	t.Run("open session", func(t *testing.T) {
		a := newFakeAgent()
		a.initResult = agentInit("@agentclientprotocol/codex-acp", true)
		m := agyModel(t, a, Settings{SystemPromptAppend: true})
		defer m.ForceCleanup()
		if _, err := m.InitSession(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		streamTurn(t, m, sysTurn("You are Alma.", userMsg("hi")))
		if got := jsjson.MarshalString(a.params(MethodSessionResume)); got != `{"sessionId":"sess-1","cwd":"/work","mcpServers":[{"name":"alma"}],"systemPrompt":{"mode":"append","content":[{"type":"text","text":"You are Alma."}]}}` {
			t.Fatalf("session/resume %s", got)
		}
		if got := lastPrompt(a); got != `[{"type":"text","text":"hi"}]` {
			t.Fatalf("prompt %s", got)
		}
	})
	t.Run("reaped session", func(t *testing.T) {
		a := newFakeAgent()
		a.initResult = agentInit("@agentclientprotocol/codex-acp", true)
		m := agyModel(t, a, Settings{SystemPromptAppend: true, ResumeSessionID: "old"})
		defer m.ForceCleanup()
		streamTurn(t, m, sysTurn("You are Alma.", userMsg("hi")))
		if got := strings.Join(a.methods(), ","); got != "initialize,session/resume,session/prompt" {
			t.Fatalf("methods %s", got)
		}
		if got := jsjson.MarshalString(mustGet(a.params(MethodSessionResume), "systemPrompt")); got != `{"mode":"append","content":[{"type":"text","text":"You are Alma."}]}` {
			t.Fatalf("resume systemPrompt %s", got)
		}
	})
}

func TestSystemPromptClaudeMeta(t *testing.T) {
	t.Run("session/new", func(t *testing.T) {
		a := newFakeAgent()
		a.initResult = agentInit("acp-extension-claude", false)
		m := agyModel(t, a, Settings{SystemPromptAppend: true})
		defer m.ForceCleanup()
		streamTurn(t, m, sysTurn("You are Alma.", userMsg("hi")))
		if got := jsjson.MarshalString(a.params(MethodSessionNew)); got != `{"cwd":"/work","mcpServers":[{"name":"alma"}],"_meta":{"systemPrompt":{"append":"You are Alma."}}}` {
			t.Fatalf("session/new %s", got)
		}
		if got := lastPrompt(a); got != `[{"type":"text","text":"hi"}]` {
			t.Fatalf("prompt %s", got)
		}
	})
	// A resume of a session acp-extension-claude holds open changes nothing there.
	t.Run("open session keeps it inline", func(t *testing.T) {
		a := newFakeAgent()
		a.initResult = agentInit("acp-extension-claude", false)
		m := agyModel(t, a, Settings{SystemPromptAppend: true})
		defer m.ForceCleanup()
		if _, err := m.InitSession(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		streamTurn(t, m, sysTurn("You are Alma.", userMsg("hi")))
		if n := countMethod(a, MethodSessionResume); n != 0 {
			t.Fatalf("%d resumes", n)
		}
		if got := lastPrompt(a); got != `[{"type":"text","text":"System: You are Alma. "},{"type":"text","text":"hi"}]` {
			t.Fatalf("prompt %s", got)
		}
	})
}
