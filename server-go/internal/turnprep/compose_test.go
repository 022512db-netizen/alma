package turnprep

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG7dCompose: Go's turn_run agrees key by key with Node's, a changed
// key is a mismatch, a key Go has no builder for is not composed, a gated
// key Node keeps is left out, and the clocks are never compared.
func TestG7dCompose(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_LIFECYCLE", "")
	t.Setenv("ALMA_NODE_GEN_MODEL_WIRE", "")
	buf := captureLog(t)
	ins := jsonx.NewObject()
	ins.Set("parentId", "u1")
	q := &Request{ThreadID: "t", RetryKnown: true, TurnID: "turn-1", UIMessageID: "ui1", TraceByGo: true,
		SavedUser: &SavedUserInputs{ID: "u1", TurnStartedAtMs: 1700},
		Workspace: &WorkspaceInputs{},
		Keys:      []string{"Bash"}, SkillIDs: []string{}, Memories: []any{},
		Stream: BuildStream(StreamInputs{ModelID: "m", OverflowDir: "/o"}),
		Insert: ins, Tail: &nodebridge.TurnSystemTail{QuickChat: true},
		Head: &Head{SystemPrompt: "sys", DynamicContext: "dyn"}}
	c := Compose(q)
	node := *c.P
	node.GoPrepare = &nodebridge.TurnGoPrepare{ID: "t:gp1"}
	node.GenerationRequestedAtMs = 123 // a clock: never compared
	node.IsGeminiTextModel = true      // no Go builder yet
	b, _ := json.Marshal(&node)
	outs := CheckCompose(q, "t", b)
	seen := map[string]Outcome{}
	for _, o := range outs {
		seen[o.Part] = o
		if o.Part == "isGeminiTextModel" {
			if o.Why != "no Go builder" {
				t.Fatalf("isGeminiTextModel: %+v", o)
			}
			continue
		}
		if !o.Agrees && o.Why == "" {
			t.Fatalf("%s: %+v", o.Part, o)
		}
	}
	for _, k := range []string{"threadId", "turnId", "savedUserMessageId", "uiMessageId", "messageStorageId", "traceByGo",
		"effectiveToolKeys", "streamTimeoutMs", "insertOptions", "systemPrompt", "systemTailInGo", "turnStartedAtMs", "kind"} {
		if !seen[k].Agrees {
			t.Fatalf("%s: %+v\n%s", k, seen[k], buf)
		}
	}
	if _, ok := seen["generationRequestedAtMs"]; ok {
		t.Fatal("a clock compared")
	}
	if _, ok := seen["goPrepare"]; ok {
		t.Fatal("the handshake compared")
	}
	if c.P.MessageStorageID != "t--ui1" || c.P.RetryReplacementStorageID != nil {
		t.Fatalf("stream ids: %q %v", c.P.MessageStorageID, c.P.RetryReplacementStorageID)
	}
	if !strings.Contains(buf.String(), "[GoCompose] thread t: not composed isGeminiTextModel (no Go builder)") ||
		strings.Contains(buf.String(), "[GoCompose] mismatch") {
		t.Fatal(buf.String())
	}

	// A changed key mismatches; a gated key Node leaves out is not compared.
	buf.Reset()
	node.SystemPrompt = "other"
	node.SystemTailInGo = nil
	b, _ = json.Marshal(&node)
	outs = CheckCompose(q, "t", b)
	mm := 0
	for _, o := range outs {
		if o.Part == "systemTailInGo" {
			t.Fatalf("gated key compared: %+v", o)
		}
		if !o.Agrees && o.Why == "" {
			mm++
			if o.Part != "systemPrompt" {
				t.Fatalf("%s: %+v", o.Part, o)
			}
		}
	}
	if mm != 1 || !strings.Contains(buf.String(), "[GoCompose] mismatch systemPrompt, thread t: at 1: go \"sys\\\"\"") {
		t.Fatalf("%d mismatches:\n%s", mm, buf)
	}

	// A retry's replacement row is the stream's; no history section leaves
	// the lifecycle keys Node's.
	q.RetryOf = "a1"
	if c := Compose(q); c.P.RetryReplacementStorageID == nil || *c.P.RetryReplacementStorageID != "t--ui1" {
		t.Fatalf("retry replacement: %v", c.P.RetryReplacementStorageID)
	}
	q.RetryKnown = false
	if c := Compose(q); c.Owned["turnId"] || c.Not["turnId"] != "no history section" {
		t.Fatalf("turnId without a history section: owned %v why %q", c.Owned["turnId"], c.Not["turnId"])
	}

	// The kill switch.
	t.Setenv("ALMA_NODE_GEN_COMPOSE", "1")
	if ComposeEnabled() {
		t.Fatal("ALMA_NODE_GEN_COMPOSE=1 leaves compose on")
	}
	t.Setenv("ALMA_NODE_GEN_COMPOSE", "")
	t.Setenv("ALMA_NODE_GEN_OWNER", "1")
	if ComposeEnabled() {
		t.Fatal("ALMA_NODE_GEN_OWNER=1 leaves compose on")
	}
}

// TestG7dComposeFlags: the env-read flags follow Node's gates, a Gemini
// text model leaves initialActiveTools Node's, and Node's env is the
// child's, not this process's.
func TestG7dComposeFlags(t *testing.T) {
	env := map[string]string{"HOME": "/h", "ALMA_GO_TURN_PROMPT_CACHE": "1", "ALMA_GO_TURN_AI_MODEL": "1"}
	att := jsonx.NewObject()
	att.Set("modelId", "gpt-x")
	att.Set("imageOutput", false)
	q := &Request{Native: &NativeInputs{Getenv: func(k string) string { return env[k] }}, Attempt: att,
		Messages: []any{}, Keys: []string{"Bash"}, ActiveTools: []string{"Bash"}}
	run := func(typ, baseURL string) *Composed {
		c := &Composed{P: &nodebridge.TurnPrepareResponse{Provider: &nodebridge.TurnProvider{Type: typ, BaseURL: baseURL}},
			Owned: map[string]bool{"provider": true}, Not: map[string]string{}}
		composeFlags(q, c)
		return c
	}
	c := run("openai", "")
	if !c.P.PromptCacheInGo || string(c.P.SystemWithCache) != "[]" || !c.P.AIModelInGo || !c.P.UseWireSafeBinaryCompactionEstimate ||
		c.P.CompactionArchive == nil || !c.P.CompactionArchive.Enabled || string(c.P.UIMessagesForCompaction) != "[]" {
		t.Fatalf("openai: %+v", c.P)
	}
	if c := run("azure", ""); c.P.AIModelInGo || !c.Owned["aiModelInGo"] {
		t.Fatal("azure without a base URL is Node's model")
	}
	if c := run("lmstudio", ""); c.P.AIModelInGo {
		t.Fatal("a type Go does not build")
	}
	att.Set("imageOutput", true)
	if c := run("google", ""); c.P.PromptCacheInGo || c.P.ThoughtSignaturesInGo || c.Owned["systemWithCache"] {
		t.Fatal("a Gemini image model without thought signatures in Go keeps the cache Node's")
	}
	env["ALMA_COMPACTION_ARCHIVE"] = "0"
	if c := run("openai", ""); c.P.CompactionArchive.Enabled {
		t.Fatal("ALMA_COMPACTION_ARCHIVE=0")
	}

	att.Set("modelId", "gemini-2.5-pro")
	q.ThreadID, q.RetryKnown, q.SkillIDs, q.Memories = "t", true, []string{}, []any{}
	q.TurnID, q.UIMessageID, q.SavedUser, q.Workspace = "turn-1", "ui1", &SavedUserInputs{ID: "u1"}, &WorkspaceInputs{}
	q.Stream, q.Insert = BuildStream(StreamInputs{ModelID: "m", OverflowDir: "/o"}), jsonx.NewObject()
	q.Tail, q.Head = &nodebridge.TurnSystemTail{QuickChat: true}, &Head{SystemPrompt: "sys"}
	if c := Compose(q); c.Owned["initialActiveTools"] || c.Not["initialActiveTools"] == "" {
		t.Fatalf("gemini: owned %v", c.Owned["initialActiveTools"])
	}
	att.Set("modelId", "gpt-x")
	if c := Compose(q); !c.Owned["initialActiveTools"] || c.P.InitialActiveTools == nil || (*c.P.InitialActiveTools)[0] != "Bash" {
		t.Fatalf("initialActiveTools: %q", c.Not["initialActiveTools"])
	}
	// A hand-picked list is cut by gateChosenTools after the keys.
	q.Keys, q.ActiveTools = []string{"Bash", "WebFetch"}, []string{"Bash", "WebFetch", "ToolSearch"}
	q.Chosen = &ChosenGate{Catalog: []string{"Bash", "BashOutput", "WebFetch", "Read"}, ToolKeys: []string{"Bash"}, SkillRequired: []string{}}
	if c := Compose(q); c.Owned["initialActiveTools"] || c.Not["initialActiveTools"] == "" {
		t.Fatalf("chosen, no provider: owned %v", c.Owned["initialActiveTools"])
	}
	q.Provider = jsonx.NewObject()
	q.Provider.Set("type", "openai")
	if c := Compose(q); c.Owned["initialActiveTools"] || !strings.Contains(c.Not["initialActiveTools"], "artifacts") {
		t.Fatalf("chosen, no row: not %q", c.Not["initialActiveTools"])
	}
	art := true
	q.Artifacts = &art
	c = Compose(q)
	if !c.Owned["initialActiveTools"] || !reflect.DeepEqual(*c.P.InitialActiveTools, []string{"Bash", "Read", "BashOutput"}) {
		t.Fatalf("chosen: %v (%q)", c.P.InitialActiveTools, c.Not["initialActiveTools"])
	}
	if !c.Owned["effectiveToolKeys"] || !reflect.DeepEqual(c.P.EffectiveToolKeys, []string{"Bash"}) {
		t.Fatalf("chosen keys: %v (%q)", c.P.EffectiveToolKeys, c.Not["effectiveToolKeys"])
	}
	q.Provider.Set("type", "acp")
	if c := Compose(q); c.Owned["initialActiveTools"] || c.Owned["effectiveToolKeys"] {
		t.Fatalf("acp: owned")
	}
	// Inputs Go could not read leave both to Node.
	q.Provider.Set("type", "openai")
	q.ActiveToolsWhy = "picked"
	if c := Compose(q); c.Owned["initialActiveTools"] || c.Not["initialActiveTools"] != "picked" {
		t.Fatalf("picked: owned %v, not %q", c.Owned["initialActiveTools"], c.Not["initialActiveTools"])
	}
	if c := Compose(q); c.Owned["effectiveToolKeys"] {
		t.Fatalf("picked: keys owned")
	}
}

// TestG7dComposeProviderOptions: the request rides the turn_run only when
// Node's gate would hand it to Go's runner.
func TestG7dComposeProviderOptions(t *testing.T) {
	env := map[string]string{"ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER": "1"}
	block := jsonx.NewObject()
	block.Set("type", "openai")
	block.Set("name", "OpenAI")
	req := jsonx.NewObject()
	req.Set("modelId", "gpt-x")
	req.Set("provider", block)
	req.Set("userProviderOptions", nil)
	q := &Request{ProvOpts: req, Native: &NativeInputs{Getenv: func(k string) string { return env[k] }}}
	run := func() *Composed {
		c := &Composed{P: &nodebridge.TurnPrepareResponse{}, Owned: map[string]bool{}, Not: map[string]string{}}
		composeProviderOptions(q, c)
		return c
	}
	if c := run(); !c.Owned["providerOptionsInGo"] || string(c.P.ProviderOptionsInGo) != string(jsonx.Marshal(req)) {
		t.Fatalf("openai: %v", c.Not)
	}
	user := jsonx.NewObject()
	user.Set("openai", jsonx.NewObject())
	req.Set("userProviderOptions", user)
	if c := run(); c.Owned["providerOptionsInGo"] {
		t.Fatal("the user's providerOptions are Node's")
	}
	req.Set("userProviderOptions", jsonx.NewObject())
	block.Set("type", "openrouter")
	if c := run(); c.Owned["providerOptionsInGo"] {
		t.Fatal("openrouter reads the effort in Node")
	}
	block.Set("type", "openai")
	block.Set("name", " __proto__ .x")
	if c := run(); c.Owned["providerOptionsInGo"] {
		t.Fatal("a __proto__ provider name")
	}
	block.Set("name", "OpenAI")
	env["ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER"] = ""
	if c := run(); c.Owned["providerOptionsInGo"] {
		t.Fatal("the gate is off")
	}
}

// TestComposeVision: turnVisionInput is the capability read with the
// history, absent when undefined, and Node's while Go could not read it.
func TestComposeVision(t *testing.T) {
	c := &Composed{P: &nodebridge.TurnPrepareResponse{}, Owned: map[string]bool{}, Not: map[string]string{}}
	composeVision(&Request{}, c)
	if c.Owned["turnVisionInput"] || c.Not["turnVisionInput"] != "no history section" {
		t.Fatalf("unread: %+v", c)
	}
	c = &Composed{P: &nodebridge.TurnPrepareResponse{}, Owned: map[string]bool{}, Not: map[string]string{}}
	composeVision(&Request{VisionRead: true, VisionWhy: "no provider row (a plugin or built-in provider)"}, c)
	if c.Owned["turnVisionInput"] {
		t.Fatal("a why owned the key")
	}
	f := false
	c = &Composed{P: &nodebridge.TurnPrepareResponse{}, Owned: map[string]bool{}, Not: map[string]string{}}
	composeVision(&Request{VisionRead: true, Vision: &f}, c)
	if !c.Owned["turnVisionInput"] || c.P.TurnVisionInput == nil || *c.P.TurnVisionInput {
		t.Fatalf("false: %+v", c.P.TurnVisionInput)
	}
	c = &Composed{P: &nodebridge.TurnPrepareResponse{}, Owned: map[string]bool{}, Not: map[string]string{}}
	composeVision(&Request{VisionRead: true}, c)
	if !c.Owned["turnVisionInput"] || c.P.TurnVisionInput != nil {
		t.Fatalf("undefined: %+v", c.P.TurnVisionInput)
	}
}

func TestComposeSummary(t *testing.T) {
	for _, c := range []struct {
		q         Request
		owned     bool
		has, inGo bool
		why       string
	}{
		{Request{}, false, false, false, "no history section"},
		{Request{SummaryRead: true, SummaryWhy: "plugin summary provider"}, false, false, false, "plugin summary provider"},
		{Request{SummaryRead: true}, true, false, false, ""},
		{Request{SummaryRead: true, SummaryHas: true}, true, true, false, ""},
		{Request{SummaryRead: true, SummaryHas: true, SummaryIsTurn: true}, true, true, true, ""},
		{Request{SummaryRead: true, SummaryIsTurn: true}, true, false, false, ""},
	} {
		got := &Composed{P: &nodebridge.TurnPrepareResponse{}, Owned: map[string]bool{}, Not: map[string]string{}}
		composeSummary(&c.q, got)
		for _, k := range []string{"hasSummaryModel", "compactSummaryInGo"} {
			if got.Owned[k] != c.owned || got.Not[k] != c.why {
				t.Errorf("%+v %s: owned %v why %q", c.q, k, got.Owned[k], got.Not[k])
			}
		}
		if got.P.HasSummaryModel != c.has || got.P.CompactSummaryInGo != c.inGo {
			t.Errorf("%+v: has %v inGo %v", c.q, got.P.HasSummaryModel, got.P.CompactSummaryInGo)
		}
	}
}
