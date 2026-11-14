package openai

import (
	"sort"

	"github.com/yetone/alma/server-go/ai/provider"
)

// chatToolCall is a TrackedToolCall.
type chatToolCall struct {
	id, name, args string
	finished       bool
}

// chatToolCallTracker is provider-utils' StreamingToolCallTracker with
// typeValidation 'if-present' (no metadata hooks).
type chatToolCallTracker struct {
	calls map[int]*chatToolCall
}

func newChatToolCallTracker() *chatToolCallTracker {
	return &chatToolCallTracker{calls: map[int]*chatToolCall{}}
}

// processDelta handles one delta.tool_calls item (a JS-like object). It
// returns the parts to emit, or an InvalidResponseDataError.
func (t *chatToolCallTracker) processDelta(delta any) ([]provider.StreamPart, error) {
	index := len(t.calls)
	if i, ok := chatInt(chatGet(delta, "index")); ok {
		index = i
	}
	fn := chatGet(delta, "function")
	call, exists := t.calls[index]
	if !exists {
		if typ := chatGet(delta, "type"); typ != nil && typ != "function" {
			return nil, provider.NewInvalidResponseDataError(delta, "Expected 'function' type.")
		}
		id, ok := chatGet(delta, "id").(string)
		if !ok {
			return nil, provider.NewInvalidResponseDataError(delta, "Expected 'id' to be a string.")
		}
		name, ok := chatGet(fn, "name").(string)
		if !ok {
			return nil, provider.NewInvalidResponseDataError(delta, "Expected 'function.name' to be a string.")
		}
		args, _ := chatGet(fn, "arguments").(string)
		t.calls[index] = &chatToolCall{id: id, name: name, args: args}
		parts := []provider.StreamPart{{Type: provider.StreamToolInputStart, ID: id, ToolName: name}}
		if args != "" {
			parts = append(parts, provider.StreamPart{Type: provider.StreamToolInputDelta, ID: id, Delta: args})
		}
		return parts, nil
	}
	if call.finished {
		return nil, nil
	}
	if args, ok := chatGet(fn, "arguments").(string); ok {
		call.args += args
		return []provider.StreamPart{{Type: provider.StreamToolInputDelta, ID: call.id, Delta: args}}, nil
	}
	return nil, nil
}

// flush finishes every open call in index order.
func (t *chatToolCallTracker) flush() []provider.StreamPart {
	idx := make([]int, 0, len(t.calls))
	for i := range t.calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	var parts []provider.StreamPart
	for _, i := range idx {
		c := t.calls[i]
		if c.finished {
			continue
		}
		parts = append(parts,
			provider.StreamPart{Type: provider.StreamToolInputEnd, ID: c.id},
			provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: c.id, ToolName: c.name, Input: c.args},
		)
		c.finished = true
	}
	return parts
}
