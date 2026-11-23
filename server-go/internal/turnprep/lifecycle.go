package turnprep

// G7 4.3 step 3, part 2: two more of the groups of turn_run fields Go took
// from Node's begin (PLAN.md "G7 4.3 step 3"), each built in Go, compared
// byte for byte with Node's, logged on a mismatch and adopted only when
// they agree:
//
//   - LIFECYCLE (group 5, ALMA_NODE_GEN_LIFECYCLE): threadId, bgResume and
//     the begin's protocol flags (touchPush, lazyContexts, genFrames,
//     genDelete, finishPush, rowPush, retryPush). Node's begin sets each
//     flag for every turn Go runs (one begin call site, whose host has the
//     hooks), so Go knows them; bgResume is the history section's source.
//   - MODEL_WIRE (group 6, ALMA_NODE_GEN_MODEL_WIRE): providerId and
//     modelId (parseModelString of the turn's model), provider
//     (publicProviderConfig of the database row), effectiveProviderType,
//     hasCalledOtherToolsInSession and disableParallelToolCalls.
//
// What is still Node's is logged as a borrow: the ids Node's begin mints
// (turnId, savedUserMessageId), the workspace AutoWorktree sets up, the
// begin's clocks; opencode-go's API format (the model list's lookup) and
// openrouter's reasoning gate. Plugin and ACP turns stay Node's whole
// (group 8). ALMA_NODE_GEN_OWNER and _REGISTRY imply both switches.

import (
	"bytes"
	"encoding/json"
	"log"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// ModelWireInputs is what Go reads for group 6 at turn_prompt: the turn's
// model string and its provider row (nil with RowWhy when none).
type ModelWireInputs struct {
	Model  string
	Row    *jsonx.Object
	RowWhy string
}

// lifecycleNode is Node's lifecycle fields in a fixed order.
func lifecycleNode(p *nodebridge.TurnPrepareResponse) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("threadId", p.ThreadID)
	o.Set("bgResume", p.BgResume)
	o.Set("touchPush", p.TouchPush)
	o.Set("lazyContexts", p.LazyContexts)
	o.Set("genFrames", p.GenFrames)
	o.Set("genDelete", p.GenDelete)
	o.Set("finishPush", p.FinishPush)
	o.Set("rowPush", p.RowPush)
	o.Set("retryPush", p.RetryPush)
	return o
}

// GoLifecycle is the lifecycle group as Go builds it for a turn on
// threadID whose send's source is source.
func GoLifecycle(threadID, source string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("threadId", threadID)
	o.Set("bgResume", source == "background-resume")
	for _, k := range []string{"touchPush", "lazyContexts", "genFrames", "genDelete", "finishPush", "rowPush", "retryPush"} {
		o.Set(k, true)
	}
	return o
}

func checkLifecycle(q *Request, p *nodebridge.TurnPrepareResponse) Outcome {
	o := Outcome{Part: "lifecycle"}
	switch {
	case genKilled("ALMA_NODE_GEN_LIFECYCLE"):
		o.Why = "ALMA_NODE_GEN_LIFECYCLE"
		return o
	case !q.RetryKnown:
		o.Why = "no history section"
		return o
	}
	g := GoLifecycle(q.ThreadID, q.Source)
	a, b := jsonx.Marshal(g), jsonx.Marshal(lifecycleNode(p))
	if !bytes.Equal(a, b) {
		o.Diff = firstDiff(a, b)
		return o
	}
	o.Agrees = true
	p.ThreadID, _ = g.Val("threadId").(string)
	p.BgResume = g.Val("bgResume") == true
	p.TouchPush, p.LazyContexts, p.GenFrames, p.GenDelete = true, true, true, true
	p.FinishPush, p.RowPush, p.RetryPush = true, true, true
	log.Printf("[GoPrepare] thread %s: lifecycle borrows turnId, savedUserMessageId, workspacePath, workspaceHostId, turnStartedAtMs, generationRequestedAtMs (Node's begin)", q.ThreadID)
	return o
}

// modelWireNode is Node's model/provider fields in a fixed order.
func modelWireNode(p *nodebridge.TurnPrepareResponse) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("providerId", p.ProviderID)
	o.Set("modelId", p.ModelID)
	var prov any
	if p.Provider != nil {
		b, _ := json.Marshal(p.Provider)
		prov, _ = jsonx.Parse(b)
	}
	o.Set("provider", prov)
	o.Set("effectiveProviderType", p.EffectiveProviderType)
	o.Set("hasCalledOtherToolsInSession", p.HasCalledOtherToolsInSession)
	o.Set("disableParallelToolCalls", p.DisableParallelToolCalls)
	return o
}

// GoModelWire is the model/provider group as Go builds it, the fields it
// leaves Node's (with node's value in place) and why, or why there is
// none. node is Node's projection (modelWireNode).
func GoModelWire(in *ModelWireInputs, node *jsonx.Object) (*jsonx.Object, []presendBorrow, string) {
	switch {
	case in == nil || in.Model == "":
		return nil, nil, "no history section"
	case strings.HasPrefix(in.Model, "plugin:"):
		return nil, nil, "plugin provider"
	}
	pid, mid, ok := parseModelString(in.Model)
	if !ok {
		return nil, nil, "model not parsed (an unprefixed model is resolved by Node)"
	}
	if in.Row == nil {
		why := in.RowWhy
		if why == "" {
			why = "no provider row"
		}
		return nil, nil, why
	}
	typ, _ := in.Row.Val("type").(string)
	if typ == "acp" {
		return nil, nil, "ACP provider"
	}
	var borrows []presendBorrow
	o := jsonx.NewObject()
	o.Set("providerId", pid)
	o.Set("modelId", mid)
	// The struct Go's turn reads (TurnProvider), as Node's is read.
	var tp nodebridge.TurnProvider
	if json.Unmarshal(jsonx.Marshal(PublicProviderConfig(in.Row)), &tp) != nil {
		return nil, nil, "provider row not a provider config"
	}
	b, _ := json.Marshal(tp)
	prov, _ := jsonx.Parse(b)
	o.Set("provider", prov)
	switch typ {
	case "opencode-go":
		o.Set("effectiveProviderType", node.Val("effectiveProviderType"))
		borrows = append(borrows, presendBorrow{"effectiveProviderType", "opencode-go's API format is the model list's"})
	case "kimi-coding-plan":
		o.Set("effectiveProviderType", "anthropic")
	default:
		o.Set("effectiveProviderType", typ)
	}
	o.Set("hasCalledOtherToolsInSession", false)
	if typ == "openrouter" {
		o.Set("disableParallelToolCalls", node.Val("disableParallelToolCalls"))
		borrows = append(borrows, presendBorrow{"disableParallelToolCalls", "openrouter's reasoning gate"})
	} else {
		o.Set("disableParallelToolCalls", false)
	}
	return o, borrows, ""
}

func checkModelWire(q *Request, p *nodebridge.TurnPrepareResponse) Outcome {
	o := Outcome{Part: "model wire"}
	if genKilled("ALMA_NODE_GEN_MODEL_WIRE") {
		o.Why = "ALMA_NODE_GEN_MODEL_WIRE"
		return o
	}
	node := modelWireNode(p)
	g, borrows, why := GoModelWire(q.ModelWire, node)
	if g == nil {
		o.Why = why
		return o
	}
	for _, b := range borrows {
		log.Printf("[GoPrepare] thread %s: model wire borrows %s (%s)", q.ThreadID, b.field, b.why)
	}
	a, b := jsonx.Marshal(g), jsonx.Marshal(node)
	if !bytes.Equal(a, b) {
		o.Diff = firstDiff(a, b)
		return o
	}
	o.Agrees = true
	p.ProviderID, _ = g.Val("providerId").(string)
	p.ModelID, _ = g.Val("modelId").(string)
	var tp nodebridge.TurnProvider
	if json.Unmarshal(jsonx.Marshal(g.Val("provider")), &tp) == nil {
		p.Provider = &tp
	}
	p.EffectiveProviderType, _ = g.Val("effectiveProviderType").(string)
	p.HasCalledOtherToolsInSession = g.Val("hasCalledOtherToolsInSession") == true
	p.DisableParallelToolCalls = g.Val("disableParallelToolCalls") == true
	return o
}

// parseModelString is model-utils.ts parseModelString (embeddings'
// ParseModelString, kept here so turnprep's imports stay small).
func parseModelString(m string) (providerID, modelID string, ok bool) {
	if strings.HasPrefix(m, "plugin:") {
		parts := strings.Split(m, ":")
		if len(parts) >= 4 {
			if mid := strings.Join(parts[3:], ":"); mid != "" {
				return strings.Join(parts[:3], ":"), mid, true
			}
		}
		return "", "", false
	}
	i := strings.IndexByte(m, ':')
	if i <= 0 || i == len(m)-1 {
		return "", "", false
	}
	return m[:i], m[i+1:], true
}
