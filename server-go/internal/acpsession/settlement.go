package acpsession

import (
	"regexp"
	"sync"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// toolPartSettlement.ts: what a tool part becomes when its turn ends without
// a result, and the results ACP agents report only through tool_call_update.

// NoToolResultRecorded is NO_TOOL_RESULT_RECORDED.
const NoToolResultRecorded = "No result was recorded for this tool call (the turn ended before its output reached Alma)."

const maxSideChannelResults = 2000

// SideChannelResult is a result reported through tool_call_update.
type SideChannelResult struct {
	Output  any
	IsError bool
}

// SideChannel is the bounded store of those results (LRU by insertion).
type SideChannel struct {
	mu    sync.Mutex
	order []string
	m     map[string]SideChannelResult
}

// NewSideChannel returns an empty store.
func NewSideChannel() *SideChannel { return &SideChannel{m: map[string]SideChannelResult{}} }

var dupSuffixRE = regexp.MustCompile(`_dup_\d+$`)

// Record is recordSideChannelToolResult.
func (c *SideChannel) Record(toolCallID string, r SideChannelResult) {
	if toolCallID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[toolCallID]; ok {
		for i, k := range c.order {
			if k == toolCallID {
				c.order = append(c.order[:i], c.order[i+1:]...)
				break
			}
		}
	}
	c.m[toolCallID] = r
	c.order = append(c.order, toolCallID)
	for len(c.order) > maxSideChannelResults {
		delete(c.m, c.order[0])
		c.order = c.order[1:]
	}
}

// Get is getSideChannelToolResult: the id, else its _dup_N base.
func (c *SideChannel) Get(toolCallID string) (SideChannelResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r, ok := c.m[toolCallID]; ok {
		return r, true
	}
	r, ok := c.m[dupSuffixRE.ReplaceAllString(toolCallID, "")]
	return r, ok
}

// Clear is clearSideChannelToolResults.
func (c *SideChannel) Clear() {
	c.mu.Lock()
	c.order, c.m = nil, map[string]SideChannelResult{}
	c.mu.Unlock()
}

// IsUnfinishedToolState: input-streaming or input-available.
func IsUnfinishedToolState(s string) bool { return s == "input-streaming" || s == "input-available" }

func hasOutput(v any) bool {
	if v == nil || jsjson.IsUndefined(v) || v == ai.JSNull {
		return false
	}
	s, isStr := v.(string)
	return !isStr || s != ""
}

// Settled is a settled part's state, output (nil = dropped) and error text.
type Settled struct {
	State     string
	Output    any
	ErrorText string
}

// SettleUnfinishedToolPart is settleUnfinishedToolPart over a part's state
// and output; a finished part comes back as it is.
func SettleUnfinishedToolPart(state string, output any, side *SideChannelResult) Settled {
	if !IsUnfinishedToolState(state) {
		return Settled{State: state, Output: output}
	}
	if side != nil {
		if side.IsError {
			text, _ := side.Output.(string)
			if text == "" {
				text = "Tool execution failed"
			}
			return Settled{State: "output-error", Output: output, ErrorText: text}
		}
		out := side.Output
		if out == nil || jsjson.IsUndefined(out) {
			out = ""
		}
		return Settled{State: "output-available", Output: out}
	}
	if hasOutput(output) {
		return Settled{State: "output-available", Output: output}
	}
	return Settled{State: "output-error", ErrorText: NoToolResultRecorded}
}
