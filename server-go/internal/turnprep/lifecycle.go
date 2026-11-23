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
// Part 3 closes the rest of both groups but the clocks: turnId (Go mints
// it at turn_prompt, Stream.TurnID, and Node's begin runs the turn on it),
// savedUserMessageId (the row Go's S4a save or Go's entry wrote for the
// send, SavedUserInputs), workspacePath and workspaceHostId (read from the
// thread row at turn_run, after Node's AutoWorktree and session-workspace
// provisioning wrote it, WorkspaceInputs); opencode-go's API format
// (turns.OpenCodeGoFormat over the row's model list) and openrouter's
// parallel-tool gate (the effort resolveReasoningEffort settles on, and
// the turn's tool list). What is still Node's is logged as a borrow: the
// begin's clocks (turnStartedAtMs, generationRequestedAtMs), which time
// Node's own prepare, and any piece whose inputs Go lacks for the turn.
// Plugin and ACP turns stay Node's whole (group 8). ALMA_NODE_GEN_OWNER
// and _REGISTRY imply both switches.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// ModelWireInputs is what Go reads for group 6 at turn_prompt: the turn's
// model string and its provider row (nil with RowWhy when none); for an
// opencode-go row, the model's API format (turns.OpenCodeGoFormat); and
// whether reasoning is on for the turn (the effort Node's
// buildTurnProviderOptions settles on is not "off"; nil with ReasoningWhy
// when Go could not read its inputs). Tools is the turn's tool count Go
// built (ToolsKnown: q.Tools is Go's), which checkModelWire fills in.
type ModelWireInputs struct {
	Model            string
	Row              *jsonx.Object
	RowWhy           string
	OpenCodeGoFormat string
	ReasoningOn      *bool
	ReasoningWhy     string
	Tools            int
	ToolsKnown       bool
}

// SavedUserInputs is the send's user row as Go knows it (4.3 step 3 part
// 3): ID is the row Go's S4a save (or Go's entry) wrote for the send, ""
// for a send with no user row (a retry, a background resume); Why: Go
// does not know (Node saved the row itself, or no save reached Go).
type SavedUserInputs struct {
	ID  string
	Why string
	// TurnStartedAtMs (G7 part 6): the turn clock Go's entry stamped for
	// the send (nodebridge.TurnBeginInGo), on its first prompt only; 0: none.
	TurnStartedAtMs int64
}

// WorkspaceInputs is the turn's workspace as Go reads it from the thread
// row at turn_run (prepareTurn's resolution: the artifact workspace in
// artifacts mode, else the thread's, after AutoWorktree or a session
// workspace moved the thread there). nil Path/HostID: null. Why: no read.
type WorkspaceInputs struct {
	Path   *string
	HostID *string
	Why    string
}

func strOrNil(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

// lifecycleNode is Node's lifecycle fields in a fixed order.
func lifecycleNode(p *nodebridge.TurnPrepareResponse) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("threadId", p.ThreadID)
	o.Set("turnId", p.TurnID)
	o.Set("savedUserMessageId", strOrNil(p.SavedUserMessageID))
	o.Set("workspacePath", strOrNil(p.WorkspacePath))
	o.Set("workspaceHostId", strOrNil(p.WorkspaceHostID))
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

// GoLifecycle is the lifecycle group as Go builds it for q's turn, and the
// fields it leaves Node's (node's value in place, node being Node's
// projection, lifecycleNode) and why.
func GoLifecycle(q *Request, node *jsonx.Object) (*jsonx.Object, []presendBorrow) {
	var borrows []presendBorrow
	o := jsonx.NewObject()
	o.Set("threadId", q.ThreadID)
	if q.TurnID != "" {
		o.Set("turnId", q.TurnID)
	} else {
		o.Set("turnId", node.Val("turnId"))
		borrows = append(borrows, presendBorrow{"turnId", "no turnId minted"})
	}
	switch {
	case q.SavedUser == nil:
		o.Set("savedUserMessageId", node.Val("savedUserMessageId"))
		borrows = append(borrows, presendBorrow{"savedUserMessageId", "not read"})
	case q.SavedUser.Why != "":
		o.Set("savedUserMessageId", node.Val("savedUserMessageId"))
		borrows = append(borrows, presendBorrow{"savedUserMessageId", q.SavedUser.Why})
	case q.SavedUser.ID == "":
		o.Set("savedUserMessageId", nil)
	default:
		o.Set("savedUserMessageId", q.SavedUser.ID)
	}
	if w := q.Workspace; w == nil || w.Why != "" {
		why := "not read"
		if w != nil {
			why = w.Why
		}
		o.Set("workspacePath", node.Val("workspacePath"))
		o.Set("workspaceHostId", node.Val("workspaceHostId"))
		borrows = append(borrows, presendBorrow{"workspacePath, workspaceHostId", why})
	} else {
		o.Set("workspacePath", strOrNil(w.Path))
		o.Set("workspaceHostId", strOrNil(w.HostID))
	}
	o.Set("bgResume", q.Source == "background-resume")
	for _, k := range []string{"touchPush", "lazyContexts", "genFrames", "genDelete", "finishPush", "rowPush", "retryPush"} {
		o.Set(k, true)
	}
	// The begin's clocks (G7 part 6): Go's own when its entry stamped the
	// turn (checkLifecycle requires Node's prepare adopted it) and its
	// runner stamps the stream's start; else Node's prepare clocks.
	if q.SavedUser == nil || q.SavedUser.TurnStartedAtMs == 0 {
		borrows = append(borrows, presendBorrow{"turnStartedAtMs", "Node's prepare clock"})
	}
	if !nodebridge.TurnBeginInGo() {
		borrows = append(borrows, presendBorrow{"generationRequestedAtMs", "Node's prepare clock"})
	}
	return o, borrows
}

func optStr(v any) *string {
	s, ok := v.(string)
	if !ok {
		return nil
	}
	return &s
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
	node := lifecycleNode(p)
	g, borrows := GoLifecycle(q, node)
	a, b := jsonx.Marshal(g), jsonx.Marshal(node)
	if !bytes.Equal(a, b) {
		o.Diff = firstDiff(a, b)
		return o
	}
	if su := q.SavedUser; su != nil && su.TurnStartedAtMs != 0 && float64(su.TurnStartedAtMs) != p.TurnStartedAtMs {
		o.Diff = fmt.Sprintf("turnStartedAtMs: go %d, node %s", su.TurnStartedAtMs, strconv.FormatFloat(p.TurnStartedAtMs, 'f', -1, 64))
		return o
	}
	o.Agrees = true
	p.ThreadID, _ = g.Val("threadId").(string)
	p.TurnID, _ = g.Val("turnId").(string)
	p.SavedUserMessageID = optStr(g.Val("savedUserMessageId"))
	p.WorkspacePath = optStr(g.Val("workspacePath"))
	p.WorkspaceHostID = optStr(g.Val("workspaceHostId"))
	p.BgResume = g.Val("bgResume") == true
	p.TouchPush, p.LazyContexts, p.GenFrames, p.GenDelete = true, true, true, true
	p.FinishPush, p.RowPush, p.RetryPush = true, true, true
	for _, b := range borrows {
		log.Printf("[GoPrepare] thread %s: lifecycle borrows %s (%s)", q.ThreadID, b.field, b.why)
	}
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
		if in.OpenCodeGoFormat == "anthropic" {
			o.Set("effectiveProviderType", "anthropic")
		} else {
			o.Set("effectiveProviderType", "custom")
		}
	case "kimi-coding-plan":
		o.Set("effectiveProviderType", "anthropic")
	default:
		o.Set("effectiveProviderType", typ)
	}
	o.Set("hasCalledOtherToolsInSession", false)
	if typ == "openrouter" {
		switch {
		case in.ReasoningOn == nil:
			why := in.ReasoningWhy
			if why == "" {
				why = "the effort's inputs"
			}
			o.Set("disableParallelToolCalls", node.Val("disableParallelToolCalls"))
			borrows = append(borrows, presendBorrow{"disableParallelToolCalls", "openrouter's reasoning gate: " + why})
		case !in.ToolsKnown:
			o.Set("disableParallelToolCalls", node.Val("disableParallelToolCalls"))
			borrows = append(borrows, presendBorrow{"disableParallelToolCalls", "openrouter's reasoning gate: the tool list is Node's"})
		default:
			o.Set("disableParallelToolCalls", *in.ReasoningOn && in.Tools > 0)
		}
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
	in := q.ModelWire
	if in != nil {
		c := *in
		c.Tools, c.ToolsKnown = len(q.Tools), q.ToolsWhy == "" && q.Tools != nil
		in = &c
	}
	g, borrows, why := GoModelWire(in, node)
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
