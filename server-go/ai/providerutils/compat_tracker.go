package providerutils

import (
	"sort"

	"github.com/yetone/alma/server-go/ai/provider"
)

// ToolCallDeltaFunction is the function part of a streamed tool call delta.
type ToolCallDeltaFunction struct {
	Name      *string `json:"name"`
	Arguments *string `json:"arguments"`
}

// ToolCallDelta is an OpenAI-compatible streamed tool call delta
// (StreamingToolCallDelta). ExtraContent carries Gemini thought signatures.
type ToolCallDelta struct {
	Index        *int                   `json:"index"`
	ID           *string                `json:"id"`
	Type         *string                `json:"type"`
	Function     *ToolCallDeltaFunction `json:"function"`
	ExtraContent *ToolCallExtraContent  `json:"extra_content"`
}

// ToolCallExtraContent is {google: {thought_signature}}.
type ToolCallExtraContent struct {
	Google *struct {
		ThoughtSignature *string `json:"thought_signature"`
	} `json:"google"`
}

// ThoughtSignature returns extra_content.google.thought_signature or "".
func (e *ToolCallExtraContent) ThoughtSignature() string {
	if e == nil || e.Google == nil || e.Google.ThoughtSignature == nil {
		return ""
	}
	return *e.Google.ThoughtSignature
}

type trackedToolCall struct {
	id, name, args string
	finished       bool
	metadata       provider.ProviderMetadata
}

// StreamingToolCallTracker ports provider-utils StreamingToolCallTracker
// (typeValidation 'none'). Parts are passed to Emit.
type StreamingToolCallTracker struct {
	Emit            func(provider.StreamPart)
	GenerateID      IDGenerator
	ExtractMetadata func(ToolCallDelta) provider.ProviderMetadata
	calls           map[int]*trackedToolCall
	length          int // JS array length (max index + 1)
}

// ProcessDelta handles one delta. Errors are InvalidResponseDataError (TS
// throws them out of the stream transform).
func (t *StreamingToolCallTracker) ProcessDelta(d ToolCallDelta) error {
	if t.calls == nil {
		t.calls = map[int]*trackedToolCall{}
	}
	index := t.length
	if d.Index != nil {
		index = *d.Index
	}
	tc := t.calls[index]
	if tc == nil {
		id := ""
		if d.ID != nil {
			id = *d.ID
		}
		if id == "" {
			if t.GenerateID == nil {
				return provider.NewInvalidResponseDataError(d, "Expected 'id' to be a string.")
			}
			id = t.GenerateID()
		}
		if d.Function == nil || d.Function.Name == nil {
			return provider.NewInvalidResponseDataError(d, "Expected 'function.name' to be a string.")
		}
		t.Emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: id, ToolName: *d.Function.Name})
		var md provider.ProviderMetadata
		if t.ExtractMetadata != nil {
			md = t.ExtractMetadata(d)
		}
		tc = &trackedToolCall{id: id, name: *d.Function.Name, metadata: md}
		if d.Function.Arguments != nil {
			tc.args = *d.Function.Arguments
		}
		t.calls[index] = tc
		if index+1 > t.length {
			t.length = index + 1
		}
		if tc.args != "" {
			t.Emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.id, Delta: tc.args})
		}
		return nil
	}
	if tc.finished {
		return nil
	}
	if d.Function != nil && d.Function.Arguments != nil {
		tc.args += *d.Function.Arguments
		t.Emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: tc.id, Delta: *d.Function.Arguments})
	}
	return nil
}

// Flush finalises unfinished tool calls in index order.
func (t *StreamingToolCallTracker) Flush() {
	idx := make([]int, 0, len(t.calls))
	for i := range t.calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		tc := t.calls[i]
		if tc.finished {
			continue
		}
		t.Emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: tc.id})
		t.Emit(provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: tc.id, ToolName: tc.name, Input: tc.args, ProviderMetadata: tc.metadata})
		tc.finished = true
	}
}
