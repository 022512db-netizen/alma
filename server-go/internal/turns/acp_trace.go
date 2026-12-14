package turns

import (
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/acp"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

type acpTraceTool struct {
	id   string
	name string
}

// unwrapACPToolName extracts the real agent tool name from an ACP dynamic
// tool call wrapper ({toolCallId, toolName, args}). Raw wrapper names must
// never leak into trace steps (Discord: xiaoyumuxi).
func unwrapACPToolName(toolName string, input any) string {
	if toolName != acp.AgentDynamicToolName {
		return toolName
	}
	switch v := input.(type) {
	case *jsjson.Object:
		if v != nil {
			if n := v.GetString("toolName"); n != "" && n != acp.AgentDynamicToolName {
				return n
			}
		}
	case map[string]any:
		if n, _ := v["toolName"].(string); n != "" && n != acp.AgentDynamicToolName {
			return n
		}
	case string:
		if dec, err := jsjson.DecodeString(v); err == nil {
			if o, ok := dec.(*jsjson.Object); ok && o != nil {
				if n := o.GetString("toolName"); n != "" && n != acp.AgentDynamicToolName {
					return n
				}
			}
		}
	}
	return toolName
}

func shouldReplaceACPToolName(cur, next, id string) bool {
	if next == "" || next == acp.AgentDynamicToolName {
		return false
	}
	if cur == "" || cur == acp.AgentDynamicToolName || cur == id {
		return true
	}
	return next != id
}

// dedupTraceToolCalls unwraps ACP dynamic tool names and collapses repeated
// tool-call updates for the same toolCallId within a step.
func dedupTraceToolCalls(calls []ai.StreamPart) []any {
	out := make([]acpTraceTool, 0, len(calls))
	idxByID := make(map[string]int, len(calls))
	for _, c := range calls {
		name := unwrapACPToolName(c.ToolName, c.Input)
		if c.ToolCallID != "" {
			if idx, ok := idxByID[c.ToolCallID]; ok {
				if shouldReplaceACPToolName(out[idx].name, name, c.ToolCallID) {
					out[idx].name = name
				}
				continue
			}
			idxByID[c.ToolCallID] = len(out)
		}
		out = append(out, acpTraceTool{id: c.ToolCallID, name: name})
	}
	res := make([]any, 0, len(out))
	for _, tc := range out {
		res = append(res, jsjson.Obj("toolCallId", tc.id, "toolName", tc.name))
	}
	return res
}

// acpStepTracker segments a single-step ACP stream into per-round trace steps
// in real time. ACP agents run their own internal tool loop inside one
// streamText step; without segmentation, all tool rounds collapse into one
// trace row with raw dynamic tool names (Discord: xiaoyumuxi).
//
// Rounds flush lazily on the first non-empty output of the next round so a
// turn ending right after a tool call never emits a phantom empty Reply step.
type acpStepTracker struct {
	mu             sync.Mutex
	stepNumber     int
	text           strings.Builder
	tools          []acpTraceTool
	toolIdx        map[string]int
	openTools      map[string]bool
	completedTools int
	hasOutput      bool
	stepEndedAt    int64
	finished       bool
	toolParent     func(string) string
	emit           func(*jsjson.Object)
}

func newACPStepTracker(toolParent func(string) string, emit func(*jsjson.Object)) *acpStepTracker {
	return &acpStepTracker{
		toolIdx:    map[string]int{},
		openTools:  map[string]bool{},
		toolParent: toolParent,
		emit:       emit,
	}
}

func (tr *acpStepTracker) isChild(id string) bool {
	return id != "" && tr.toolParent != nil && tr.toolParent(id) != ""
}

func (tr *acpStepTracker) upsertToolLocked(id, name string) {
	if id != "" {
		if idx, ok := tr.toolIdx[id]; ok {
			if shouldReplaceACPToolName(tr.tools[idx].name, name, id) {
				tr.tools[idx].name = name
			}
			return
		}
		tr.toolIdx[id] = len(tr.tools)
	}
	tr.tools = append(tr.tools, acpTraceTool{id: id, name: name})
}

func (tr *acpStepTracker) toolsWireLocked() []any {
	calls := make([]any, 0, len(tr.tools))
	for _, tc := range tr.tools {
		calls = append(calls, jsjson.Obj("toolCallId", tc.id, "toolName", tc.name))
	}
	return calls
}

func (tr *acpStepTracker) resetRoundLocked() {
	tr.text.Reset()
	tr.tools = nil
	clear(tr.toolIdx)
	clear(tr.openTools)
	tr.completedTools = 0
	tr.hasOutput = false
	tr.stepEndedAt = 0
}

func (tr *acpStepTracker) flushReadyLocked() {
	if tr.completedTools == 0 || len(tr.openTools) > 0 {
		return
	}
	o := jsjson.Obj(
		"stepNumber", tr.stepNumber,
		"finishReason", "tool-calls",
		"usage", jsjson.NewObject(),
		"toolCalls", tr.toolsWireLocked(),
		"text", tr.text.String(),
	)
	if tr.stepEndedAt > 0 {
		o.Set("endedAtMs", tr.stepEndedAt)
	}
	tr.stepNumber++
	tr.resetRoundLocked()
	if tr.emit != nil {
		tr.emit(o)
	}
}

// Observe tracks one stream part emitted by streamText's OnChunk callback.
func (tr *acpStepTracker) Observe(p ai.StreamPart) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.finished {
		return
	}
	switch p.Type {
	case "reasoning-delta":
		if p.Text == "" {
			return
		}
		tr.flushReadyLocked()
		tr.hasOutput = true
	case "text-delta":
		if p.Text == "" {
			return
		}
		tr.flushReadyLocked()
		tr.hasOutput = true
		tr.text.WriteString(p.Text)
	case "tool-input-start":
		id := p.ID
		if tr.isChild(id) {
			return
		}
		tr.flushReadyLocked()
		tr.hasOutput = true
		tr.upsertToolLocked(id, unwrapACPToolName(p.ToolName, nil))
		if id != "" {
			tr.openTools[id] = true
		}
	case "tool-call":
		id := p.ToolCallID
		if tr.isChild(id) {
			return
		}
		_, exists := tr.toolIdx[id]
		if !exists || (tr.completedTools > 0 && len(tr.openTools) == 0) {
			tr.flushReadyLocked()
			tr.hasOutput = true
			tr.upsertToolLocked(id, unwrapACPToolName(p.ToolName, p.Input))
			if id != "" {
				tr.openTools[id] = true
			}
			return
		}
		tr.upsertToolLocked(id, unwrapACPToolName(p.ToolName, p.Input))
	case "tool-result", "tool-error":
		id := p.ToolCallID
		if tr.isChild(id) {
			return
		}
		if tr.openTools[id] {
			delete(tr.openTools, id)
			tr.completedTools++
			if len(tr.openTools) == 0 {
				tr.stepEndedAt = traceNow().UnixMilli()
			}
		} else if _, exists := tr.toolIdx[id]; exists && len(tr.openTools) == 0 && tr.stepEndedAt == 0 {
			tr.stepEndedAt = traceNow().UnixMilli()
		}
	}
}

// FlushPending emits a completed intermediate tool round if the stream ended
// early (abort/error) before FinishStep ran.
func (tr *acpStepTracker) FlushPending() {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.finished {
		return
	}
	tr.flushReadyLocked()
}

// FinishStep builds the final trace step object from the remaining round and
// the provider's StepResult (usage, finish reasons, warnings, response).
func (tr *acpStepTracker) FinishStep(s *ai.StepResult) *jsjson.Object {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.finished = true
	var calls []any
	var text string
	if !tr.hasOutput && tr.stepNumber == 0 {
		calls = dedupTraceToolCalls(s.ToolCalls())
		text = s.Text()
	} else {
		calls = tr.toolsWireLocked()
		text = tr.text.String()
	}
	stepNum := tr.stepNumber
	if stepNum == 0 {
		stepNum = s.StepNumber
	}
	tr.stepNumber++
	tr.resetRoundLocked()
	o := jsjson.Obj("stepNumber", stepNum, "finishReason", s.FinishReason, "usage", s.Usage,
		"toolCalls", calls, "text", text)
	if s.RawFinishReason != "" {
		o.Set("rawFinishReason", s.RawFinishReason)
	}
	if s.Response.ID != "" {
		o.Set("response", jsjson.Obj("id", s.Response.ID))
	}
	if len(s.Warnings) > 0 {
		o.Set("warnings", s.Warnings)
	}
	if s.ProviderMetadata != nil {
		o.Set("providerMetadata", s.ProviderMetadata)
	}
	return o
}
