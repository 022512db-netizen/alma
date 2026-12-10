package turns

// G178: the personal agent's tool hooks in Go. wrapToolExecute, after the
// vision block, acks the user's message on the first tool of a main-thread
// turn (noteToolCall) and asks the personal gate whether the call may run;
// with the agent Go's, both were a Node round trip to Go for every call,
// and the agent's main thread and its background runs kept their tools in
// Node (mcpDirectAllowed) so the gate saw them. Where the prepare carries
// personalGate, Go runs both before the call, on its own agent, and a call
// it hands to Node says so (Gated), so Node skips them.

import (
	"regexp"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// readToolRe is visionToolBlockReason's /^read$/i.
var readToolRe = regexp.MustCompile(`(?i)^read$`)

// personalVisionBlocks is whether visionToolBlockReason blocks the call:
// then Node returns before the personal hooks, and so does Go.
func personalVisionBlocks(name string, input any, visionInput *bool) bool {
	if visionBlockReason(name, visionInput) != "" {
		return true
	}
	if visionInput != nil && *visionInput || !readToolRe.MatchString(name) {
		return false
	}
	in, ok := input.(*jsjson.Object)
	if !ok || in == nil {
		return false
	}
	p, ok := stringField(in, "file_path")
	if !ok {
		p, _ = stringField(in, "path")
	}
	return imageFileRe.MatchString(p)
}

// personalPreGate runs the personal ack and gate for one call Go may run
// itself (an MCP or native tool). blocked: block is the call's result (the
// gate's message, which those tools give the model as text). A call Go
// cannot gate exactly is left to Node's hooks: one whose input only Node
// restores ({{alma-secret:…}} references Go did not issue, lone surrogates;
// nativeInputFor) and one the vision block stops.
func (t *turn) personalPreGate(def nodebridge.TurnTool, input any, opts ai.ToolExecutionOptions) (block string, blocked bool) {
	pg := t.p.PersonalGate
	if pg == nil || t.r == nil || t.r.PersonalGate == nil || t.p.ThreadID == "" {
		return "", false
	}
	name := def.Name
	if def.MCP == nil && def.Native == nil {
		return "", false // Node runs it, hooks and all
	}
	if def.MCP == nil { // G257: the gate reads the input as the tool gets it
		ri, ok := nativeInputFor(name, input)
		if !ok {
			return "", false
		}
		input = ri
	}
	if personalVisionBlocks(name, input, t.p.TurnVisionInput) {
		return "", false
	}
	raw, err := jsjson.Marshal(input)
	if err != nil {
		return "", false
	}
	ctx := opts.Ctx
	if ctx == nil {
		ctx = t.ctx
	}
	source, userMsg := "", ""
	if pg.Source != nil {
		source = *pg.Source
	}
	if t.p.SavedUserMessageID != nil {
		userMsg = *t.p.SavedUserMessageID
	}
	block, ok := t.r.PersonalGate(ctx, name, raw, t.p.ThreadID, source, userMsg)
	if !ok {
		return "", false
	}
	if block == "" {
		t.personalGated.Store(opts.ToolCallID, true)
		return "", false
	}
	t.visit(name, rearviewFail)
	if def.MCP != nil && def.MCP.Resource == "" {
		t.setModelOutput(opts.ToolCallID, mcpModelOutput(block))
	}
	return block, true
}

// personalKeepsInNode: a held turn's (the agent's main thread, a
// background run) Task and run_script run in Node, where the tools they
// run are held to the gate; Go's subagents and scripts are not.
func (t *turn) personalKeepsInNode(def nodebridge.TurnTool, opts ai.ToolExecutionOptions) bool {
	if t.p.PersonalGate == nil || t.r == nil || t.r.PersonalHeld == nil {
		return false
	}
	switch nativeKindOf(def) {
	case "Task", "run_script":
	default:
		return false
	}
	ctx := opts.Ctx
	if ctx == nil {
		ctx = t.ctx
	}
	source := ""
	if t.p.PersonalGate.Source != nil {
		source = *t.p.PersonalGate.Source
	}
	return t.r.PersonalHeld(ctx, t.p.ThreadID, source)
}
