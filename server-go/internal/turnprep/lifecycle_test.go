package turnprep

import (
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func lifecycleTurn() *nodebridge.TurnPrepareResponse {
	return &nodebridge.TurnPrepareResponse{ThreadID: "t", TouchPush: true, LazyContexts: true, GenFrames: true, GenDelete: true, FinishPush: true, RowPush: true, RetryPush: true}
}

func TestCheckLifecycle(t *testing.T) {
	q := &Request{ThreadID: "t", RetryKnown: true}
	if o := checkLifecycle(q, lifecycleTurn()); !o.Agrees {
		t.Fatalf("plain turn: %+v", o)
	}
	q.Source = "background-resume"
	p := lifecycleTurn()
	p.BgResume = true
	if o := checkLifecycle(q, p); !o.Agrees {
		t.Fatalf("bg resume: %+v", o)
	}
	// A flag Node's begin left out is a mismatch, and Node's value stays.
	p = lifecycleTurn()
	p.RowPush = false
	if o := checkLifecycle(&Request{ThreadID: "t", RetryKnown: true}, p); o.Agrees || !strings.Contains(o.Diff, `node "false`) || p.RowPush {
		t.Fatalf("rowPush off: %+v, rowPush %v", o, p.RowPush)
	}
	if o := checkLifecycle(&Request{ThreadID: "t"}, lifecycleTurn()); o.Why != "no history section" {
		t.Fatalf("no history: %+v", o)
	}
	for _, k := range []string{"ALMA_NODE_GEN_LIFECYCLE", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "1")
			if o := checkLifecycle(q, lifecycleTurn()); o.Why != "ALMA_NODE_GEN_LIFECYCLE" {
				t.Fatalf("%s: %+v", k, o)
			}
		})
	}
}

func providerRow(typ string) *jsonx.Object {
	r := jsonx.NewObject()
	r.Set("id", "p")
	r.Set("name", "P")
	r.Set("type", typ)
	r.Set("apiKey", "secret")
	r.Set("baseURL", "http://127.0.0.1:1")
	r.Set("apiVersion", nil)
	r.Set("isResponseAPI", false)
	r.Set("useMaxCompletionTokens", nil)
	r.Set("apiFormat", nil)
	r.Set("enabled", true)
	r.Set("customHeaders", " ")
	return r
}

func modelTurn(typ, effective string) *nodebridge.TurnPrepareResponse {
	f := false
	return &nodebridge.TurnPrepareResponse{ProviderID: "p", ModelID: "m:1", EffectiveProviderType: effective,
		Provider: &nodebridge.TurnProvider{ID: "p", Name: "P", Type: typ, BaseURL: "http://127.0.0.1:1", IsResponseAPI: &f, Enabled: true}}
}

func TestCheckModelWire(t *testing.T) {
	for _, c := range []struct {
		name, typ, effective string
		parallel, agrees     bool
		borrows              int
	}{
		{"custom", "custom", "custom", false, true, 0},
		{"kimi", "kimi-coding-plan", "anthropic", false, true, 0},
		{"opencode-go", "opencode-go", "custom", false, true, 0},
		{"openrouter", "openrouter", "openrouter", true, true, 1},
		{"wrong type", "anthropic", "custom", false, false, 0},
	} {
		in := &ModelWireInputs{Model: "p:m:1", Row: providerRow(c.typ)}
		p := modelTurn(c.typ, c.effective)
		p.DisableParallelToolCalls = c.parallel
		_, borrows, why := GoModelWire(in, modelWireNode(p))
		if why != "" || len(borrows) != c.borrows {
			t.Fatalf("%s: why %q, borrows %v", c.name, why, borrows)
		}
		if o := checkModelWire(&Request{ThreadID: "t", ModelWire: in}, p); o.Agrees != c.agrees {
			t.Fatalf("%s: %+v", c.name, o)
		}
	}
	// The secret never reaches the wire, and Go's struct is what the turn reads.
	p := modelTurn("custom", "custom")
	checkModelWire(&Request{ModelWire: &ModelWireInputs{Model: "p:m:1", Row: providerRow("custom")}}, p)
	if p.Provider == nil || p.Provider.HasCustomHeaders || p.Provider.Name != "P" {
		t.Fatalf("adopted provider %+v", p.Provider)
	}
	for _, c := range []struct {
		name string
		in   *ModelWireInputs
		why  string
	}{
		{"none", nil, "no history section"},
		{"plugin", &ModelWireInputs{Model: "plugin:a:b:m"}, "plugin provider"},
		{"bare", &ModelWireInputs{Model: "m"}, "model not parsed (an unprefixed model is resolved by Node)"},
		{"no row", &ModelWireInputs{Model: "p:m"}, "no provider row"},
		{"acp", &ModelWireInputs{Model: "p:m", Row: providerRow("acp")}, "ACP provider"},
	} {
		if o := checkModelWire(&Request{ModelWire: c.in}, modelTurn("custom", "custom")); o.Why != c.why {
			t.Fatalf("%s: %+v", c.name, o)
		}
	}
	t.Setenv("ALMA_NODE_GEN_OWNER", "1")
	if o := checkModelWire(&Request{ModelWire: &ModelWireInputs{Model: "p:m:1", Row: providerRow("custom")}}, modelTurn("custom", "custom")); o.Why != "ALMA_NODE_GEN_MODEL_WIRE" {
		t.Fatalf("OWNER: %+v", o)
	}
}

func TestLifecyclePart3(t *testing.T) {
	t.Setenv("ALMA_GO_TURN_BEGIN", "0") // the clocks are TestCheckLifecycleClocks's
	ws, host := "/w", "h1"
	saved := "row-1"
	node := func() *nodebridge.TurnPrepareResponse {
		p := lifecycleTurn()
		p.TurnID = "11111111-2222-4333-8444-555555555555"
		p.SavedUserMessageID = &saved
		p.WorkspacePath, p.WorkspaceHostID = &ws, &host
		return p
	}
	q := func() *Request {
		return &Request{ThreadID: "t", RetryKnown: true, TurnID: "11111111-2222-4333-8444-555555555555",
			SavedUser: &SavedUserInputs{ID: "row-1"}, Workspace: &WorkspaceInputs{Path: &ws, HostID: &host}}
	}
	if o := checkLifecycle(q(), node()); !o.Agrees {
		t.Fatalf("all Go's: %+v", o)
	}
	for _, c := range []struct {
		name string
		edit func(*Request)
	}{
		{"turnId", func(q *Request) { q.TurnID = "99999999-2222-4333-8444-555555555555" }},
		{"saved row", func(q *Request) { q.SavedUser.ID = "row-2" }},
		{"saved none", func(q *Request) { q.SavedUser.ID = "" }},
		{"path", func(q *Request) { q.Workspace.Path = nil }},
		{"host", func(q *Request) { q.Workspace.HostID = nil }},
	} {
		p := node()
		if o := checkLifecycle(func() *Request { r := q(); c.edit(r); return r }(), p); o.Agrees || o.Diff == "" {
			t.Fatalf("%s: %+v", c.name, o)
		}
		if p.SavedUserMessageID == nil || *p.SavedUserMessageID != "row-1" || p.TurnID != "11111111-2222-4333-8444-555555555555" {
			t.Fatalf("%s: Node's values changed on a mismatch: %+v", c.name, p)
		}
	}
	// What Go does not know stays Node's (borrowed), and agrees.
	r := q()
	r.TurnID, r.SavedUser, r.Workspace = "", &SavedUserInputs{Why: "Node saved the user row (off)"}, &WorkspaceInputs{Why: "no database"}
	_, borrows := GoLifecycle(r, lifecycleNode(node()))
	if len(borrows) != 5 {
		t.Fatalf("borrows %v", borrows)
	}
	if o := checkLifecycle(r, node()); !o.Agrees {
		t.Fatalf("borrowed: %+v", o)
	}
	// A retry: no user row, no workspace.
	p := lifecycleTurn()
	r = &Request{ThreadID: "t", RetryKnown: true, SavedUser: &SavedUserInputs{}, Workspace: &WorkspaceInputs{}}
	if o := checkLifecycle(r, p); !o.Agrees || p.SavedUserMessageID != nil || p.WorkspacePath != nil {
		t.Fatalf("retry: %+v %+v", o, p)
	}
}

func TestMintTurnID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	st := MintStream(true)
	if !re.MatchString(st.TurnID) || st.Answer().Val("result").(*jsonx.Object).Val("turnId") != st.TurnID {
		t.Fatalf("turnId %q", st.TurnID)
	}
	if MintStream(true).TurnID == st.TurnID {
		t.Fatal("same turnId twice")
	}
	t.Setenv("ALMA_NODE_GEN_REGISTRY", "1")
	if st := MintStream(true); st.TurnID != "" || st.Answer().Val("result").(*jsonx.Object).Has("turnId") {
		t.Fatalf("killed: %+v", st)
	}
}

func TestModelWirePart3(t *testing.T) {
	on, off := true, false
	for _, c := range []struct {
		name, typ, format, effective string
		reasoning                    *bool
		tools                        []string
		parallel, agrees             bool
		borrows                      int
	}{
		{"ocg anthropic", "opencode-go", "anthropic", "anthropic", nil, nil, false, true, 0},
		{"ocg chat", "opencode-go", "openai-chat", "custom", nil, nil, false, true, 0},
		{"ocg wrong", "opencode-go", "anthropic", "custom", nil, nil, false, false, 0},
		{"or reasoning tools", "openrouter", "", "openrouter", &on, []string{"Read"}, true, true, 0},
		{"or reasoning no tools", "openrouter", "", "openrouter", &on, []string{}, false, true, 0},
		{"or no reasoning", "openrouter", "", "openrouter", &off, []string{"Read"}, false, true, 0},
		{"or wrong", "openrouter", "", "openrouter", &off, []string{"Read"}, true, false, 0},
		{"or tools Node's", "openrouter", "", "openrouter", &on, nil, true, true, 1},
	} {
		in := &ModelWireInputs{Model: "p:m:1", Row: providerRow(c.typ), OpenCodeGoFormat: c.format, ReasoningOn: c.reasoning}
		p := modelTurn(c.typ, c.effective)
		p.DisableParallelToolCalls = c.parallel
		q := &Request{ThreadID: "t", ModelWire: in, Tools: c.tools}
		if c.tools == nil {
			q.ToolsWhy = "no turn_tools"
		}
		cp := *in
		cp.Tools, cp.ToolsKnown = len(q.Tools), q.ToolsWhy == "" && q.Tools != nil
		_, borrows, _ := GoModelWire(&cp, modelWireNode(p))
		if len(borrows) != c.borrows {
			t.Fatalf("%s: borrows %v", c.name, borrows)
		}
		if o := checkModelWire(q, p); o.Agrees != c.agrees {
			t.Fatalf("%s: %+v", c.name, o)
		}
	}
}

// G7 part 6: the turn clock Go's entry stamped is Go's (no borrow) when
// Node's prepare adopted it, a mismatch when it did not; the stream clock
// is Go's unless ALMA_GO_TURN_BEGIN=0 (on by default since G24).
func TestCheckLifecycleClocks(t *testing.T) {
	saved := "row-1"
	p := lifecycleTurn()
	p.SavedUserMessageID = &saved
	p.TurnStartedAtMs = 1700000000123
	q := &Request{ThreadID: "t", RetryKnown: true, SavedUser: &SavedUserInputs{ID: "row-1", TurnStartedAtMs: 1700000000123}}
	_, borrows := GoLifecycle(q, lifecycleNode(p))
	for _, b := range borrows {
		if b.field == "turnStartedAtMs" {
			t.Fatalf("stamped clock borrowed: %v", borrows)
		}
	}
	if o := checkLifecycle(q, p); !o.Agrees {
		t.Fatalf("adopted: %+v", o)
	}
	p.TurnStartedAtMs = 1700000000999
	if o := checkLifecycle(q, p); o.Agrees || !strings.Contains(o.Diff, "turnStartedAtMs") {
		t.Fatalf("not adopted: %+v", o)
	}
	has := func(bs []presendBorrow, f string) bool {
		for _, b := range bs {
			if b.field == f {
				return true
			}
		}
		return false
	}
	t.Setenv("ALMA_GO_TURN_BEGIN", "0")
	if _, bs := GoLifecycle(q, lifecycleNode(p)); !has(bs, "generationRequestedAtMs") {
		t.Fatalf("off: stream clock not borrowed: %v", bs)
	}
	t.Setenv("ALMA_GO_TURN_BEGIN", "1")
	if _, bs := GoLifecycle(q, lifecycleNode(p)); has(bs, "generationRequestedAtMs") {
		t.Fatalf("on: stream clock borrowed: %v", bs)
	}
	t.Setenv("ALMA_NODE_GEN_TURN_BEGIN", "1")
	if _, bs := GoLifecycle(q, lifecycleNode(p)); !has(bs, "generationRequestedAtMs") {
		t.Fatalf("killed: stream clock not borrowed: %v", bs)
	}
}
