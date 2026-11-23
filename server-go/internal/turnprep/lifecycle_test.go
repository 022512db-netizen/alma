package turnprep

import (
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
		{"opencode-go", "opencode-go", "anthropic", false, true, 1},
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
