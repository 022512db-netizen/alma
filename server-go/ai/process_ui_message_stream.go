package ai

import (
	"errors"
	"iter"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// partialToolCall is a tool call whose input is still streaming.
type partialToolCall struct {
	text         string
	index        int
	toolName     string
	dynamic      *bool
	title        *string
	toolMetadata *jsjson.Object
}

// StreamingUIMessageState is the state processUIMessageStream builds up.
// Parts are only ever appended, so the active-part maps hold part indices.
type StreamingUIMessageState struct {
	Message      UIMessage
	FinishReason string

	activeTextParts      map[string]int
	activeReasoningParts map[string]int
	partialToolCalls     map[string]*partialToolCall
	textGrowers          map[int]*textGrower // by part index
}

// CreateStreamingUIMessageState mirrors createStreamingUIMessageState. A
// non-assistant (or nil) lastMessage starts an empty assistant message.
// The state uses lastMessage itself (no copy), like ai.
func CreateStreamingUIMessageState(lastMessage *UIMessage, messageID string) *StreamingUIMessageState {
	s := &StreamingUIMessageState{
		activeTextParts:      map[string]int{},
		activeReasoningParts: map[string]int{},
		partialToolCalls:     map[string]*partialToolCall{},
	}
	if lastMessage != nil && lastMessage.Role == "assistant" {
		s.Message = *lastMessage
	} else {
		s.Message = UIMessage{ID: messageID, Role: "assistant", Parts: []UIMessagePart{}}
	}
	return s
}

// ProcessUIMessageStreamOptions configures ProcessUIMessageStream.
type ProcessUIMessageStreamOptions struct {
	State *StreamingUIMessageState
	// Write is called after each state change that ai reports.
	Write func()
	// OnError receives 'error' chunks as errors.
	OnError func(err error)
	// OnData receives data chunks (transient ones only go here).
	OnData func(chunk UIMessageChunk)
}

// ProcessUIMessageStream mirrors processUIMessageStream: it applies each
// chunk to opts.State and passes the chunk through. A protocol violation
// (e.g. a delta for an unknown part) ends the stream with a
// *UIMessageStreamError and the offending chunk is not passed on.
// Message metadata / data part schemas and onToolCall are not supported.
func ProcessUIMessageStream(stream iter.Seq2[UIMessageChunk, error], opts ProcessUIMessageStreamOptions) iter.Seq2[UIMessageChunk, error] {
	return func(yield func(UIMessageChunk, error) bool) {
		for chunk, err := range stream {
			if err != nil {
				yield(UIMessageChunk{}, err)
				return
			}
			if err := applyUIMessageChunk(opts.State, chunk, opts); err != nil {
				yield(UIMessageChunk{}, err)
				return
			}
			if !yield(chunk, nil) {
				return
			}
		}
	}
}

func (s *StreamingUIMessageState) findToolPart(pred func(p *UIMessagePart) bool) *UIMessagePart {
	for i := range s.Message.Parts {
		p := &s.Message.Parts[i]
		if pred(p) {
			return p
		}
	}
	return nil
}

func (s *StreamingUIMessageState) getToolInvocation(toolCallID string) (*UIMessagePart, error) {
	p := s.findToolPart(func(p *UIMessagePart) bool { return p.IsToolUIPart() && p.ToolCallID == toolCallID })
	if p == nil {
		return nil, &UIMessageStreamError{ChunkType: "tool-invocation", ChunkID: toolCallID,
			Message: `No tool invocation found for tool call ID "` + toolCallID + `".`}
	}
	return p, nil
}

// toolUpdate is the options object of updateToolPart/updateDynamicToolPart.
type toolUpdate struct {
	toolName         string
	toolCallID       string
	state            string
	input            any
	output           any
	rawInput         any
	errorText        *string
	providerExecuted *bool
	preliminary      *bool
	title            *string
	toolMetadata     *jsjson.Object
	providerMetadata provider.ProviderMetadata
}

func (u toolUpdate) isResult() bool {
	return u.state == ToolStateOutputAvailable || u.state == ToolStateOutputError
}

func (s *StreamingUIMessageState) updateToolPart(u toolUpdate, dynamic bool) {
	var part *UIMessagePart
	if dynamic {
		part = s.findToolPart(func(p *UIMessagePart) bool { return p.Type == "dynamic-tool" && p.ToolCallID == u.toolCallID })
	} else {
		part = s.findToolPart(func(p *UIMessagePart) bool { return p.IsStaticToolUIPart() && p.ToolCallID == u.toolCallID })
	}
	if part != nil {
		part.State = u.state
		if dynamic {
			part.ToolName = u.toolName
		}
		part.Input = u.input
		part.Output = u.output
		part.ErrorText = u.errorText
		if dynamic {
			if u.rawInput != nil {
				part.RawInput = u.rawInput
			}
		} else {
			part.RawInput = u.rawInput
		}
		part.Preliminary = u.preliminary
		if u.title != nil {
			part.Title = u.title
		}
		if u.toolMetadata != nil {
			part.ToolMetadata = u.toolMetadata
		}
		if u.providerExecuted != nil {
			part.ProviderExecuted = u.providerExecuted
		}
		if u.providerMetadata != nil {
			if u.isResult() {
				part.ResultProviderMetadata = u.providerMetadata
			} else {
				part.CallProviderMetadata = u.providerMetadata
			}
		}
		return
	}
	np := UIMessagePart{Type: "tool-" + u.toolName, ToolCallID: u.toolCallID, State: u.state, Title: u.title,
		ToolMetadata: u.toolMetadata, Input: u.input, Output: u.output, ErrorText: u.errorText,
		ProviderExecuted: u.providerExecuted, Preliminary: u.preliminary}
	if dynamic {
		np.Type = "dynamic-tool"
		np.ToolName = u.toolName
	} else {
		np.RawInput = u.rawInput
	}
	if u.providerMetadata != nil {
		if u.isResult() {
			np.ResultProviderMetadata = u.providerMetadata
		} else {
			np.CallProviderMetadata = u.providerMetadata
		}
	}
	s.Message.Parts = append(s.Message.Parts, np)
}

func (s *StreamingUIMessageState) updateMessageMetadata(metadata any) {
	if isNullish(metadata) {
		return
	}
	if !isNullish(s.Message.Metadata) {
		s.Message.Metadata = mergeMetadata(s.Message.Metadata, metadata)
	} else {
		s.Message.Metadata = metadata
	}
}

// mergeMetadata is mergeObjects on message metadata: plain objects merge
// deeply, anything else is replaced by the override.
func mergeMetadata(base, overrides any) any {
	bo, bok := base.(*jsjson.Object)
	oo, ook := overrides.(*jsjson.Object)
	if bok && ook {
		return mergeObjects(bo, oo)
	}
	return overrides
}

func missingPartError(chunkType, id, kind, startType string) error {
	return &UIMessageStreamError{ChunkType: chunkType, ChunkID: id,
		Message: `Received ` + chunkType + ` for missing ` + kind + ` with ID "` + id + `". ` +
			`Ensure a "` + startType + `" chunk is sent before any "` + chunkType + `" chunks.`}
}

func pmOr(a, b provider.ProviderMetadata) provider.ProviderMetadata {
	if a != nil {
		return a
	}
	return b
}

// parsePartialJSONValue is parsePartialJson(text).value under the UI-layer
// convention (nil = undefined).
func parsePartialJSONValue(text string) any {
	v, _ := jsjson.ParsePartial(text)
	return fromJSValue(v)
}

func applyUIMessageChunk(s *StreamingUIMessageState, chunk UIMessageChunk, opts ProcessUIMessageStreamOptions) error {
	write := opts.Write
	if write == nil {
		write = func() {}
	}
	parts := func() []UIMessagePart { return s.Message.Parts }
	switch chunk.Type {
	case ChunkTextStart, ChunkReasoningStart:
		typ, active := "text", s.activeTextParts
		if chunk.Type == ChunkReasoningStart {
			typ, active = "reasoning", s.activeReasoningParts
		}
		s.Message.Parts = append(parts(), UIMessagePart{Type: typ, ProviderMetadata: chunk.ProviderMetadata, State: "streaming"})
		active[chunk.ID] = len(s.Message.Parts) - 1
		write()
	case ChunkTextDelta, ChunkTextEnd, ChunkReasoningDelta, ChunkReasoningEnd:
		active, kind, start := s.activeTextParts, "text part", ChunkTextStart
		if chunk.Type == ChunkReasoningDelta || chunk.Type == ChunkReasoningEnd {
			active, kind, start = s.activeReasoningParts, "reasoning part", ChunkReasoningStart
		}
		idx, ok := active[chunk.ID]
		if !ok {
			return missingPartError(chunk.Type, chunk.ID, kind, start)
		}
		p := &s.Message.Parts[idx]
		if chunk.Type == ChunkTextDelta || chunk.Type == ChunkReasoningDelta {
			p.Text = growText(&s.textGrowers, idx, p.Text, chunk.Delta)
		} else {
			p.State = "done"
			delete(active, chunk.ID)
		}
		p.ProviderMetadata = pmOr(chunk.ProviderMetadata, p.ProviderMetadata)
		write()
	case ChunkCustom:
		s.Message.Parts = append(parts(), UIMessagePart{Type: "custom", Kind: chunk.Kind, ProviderMetadata: chunk.ProviderMetadata})
		write()
	case ChunkFile, ChunkReasoningFile:
		s.Message.Parts = append(parts(), UIMessagePart{Type: chunk.Type, MediaType: chunk.MediaType, URL: chunk.URL,
			ProviderMetadata: chunk.ProviderMetadata})
		write()
	case ChunkSourceURL:
		s.Message.Parts = append(parts(), UIMessagePart{Type: "source-url", SourceID: chunk.SourceID, URL: chunk.URL,
			Title: chunk.Title, ProviderMetadata: chunk.ProviderMetadata})
		write()
	case ChunkSourceDocument:
		s.Message.Parts = append(parts(), UIMessagePart{Type: "source-document", SourceID: chunk.SourceID,
			MediaType: chunk.MediaType, Title: chunk.Title, Filename: chunk.Filename, ProviderMetadata: chunk.ProviderMetadata})
		write()
	case ChunkToolInputStart:
		n := 0
		for i := range s.Message.Parts {
			if s.Message.Parts[i].IsStaticToolUIPart() {
				n++
			}
		}
		s.partialToolCalls[chunk.ToolCallID] = &partialToolCall{toolName: chunk.ToolName, index: n,
			dynamic: chunk.Dynamic, title: chunk.Title, toolMetadata: chunk.ToolMetadata}
		s.updateToolPart(toolUpdate{toolCallID: chunk.ToolCallID, toolName: chunk.ToolName, state: ToolStateInputStreaming,
			providerExecuted: chunk.ProviderExecuted, title: chunk.Title, toolMetadata: chunk.ToolMetadata,
			providerMetadata: chunk.ProviderMetadata}, provider.IsTrue(chunk.Dynamic))
		write()
	case ChunkToolInputDelta:
		pc := s.partialToolCalls[chunk.ToolCallID]
		if pc == nil {
			return missingPartError(chunk.Type, chunk.ToolCallID, "tool call", ChunkToolInputStart)
		}
		pc.text += chunk.InputTextDelta
		s.updateToolPart(toolUpdate{toolCallID: chunk.ToolCallID, toolName: pc.toolName, state: ToolStateInputStreaming,
			input: parsePartialJSONValue(pc.text), title: pc.title, toolMetadata: pc.toolMetadata}, provider.IsTrue(pc.dynamic))
		write()
	case ChunkToolInputAvailable:
		s.updateToolPart(toolUpdate{toolCallID: chunk.ToolCallID, toolName: chunk.ToolName, state: ToolStateInputAvailable,
			input: chunk.Input, providerExecuted: chunk.ProviderExecuted, providerMetadata: chunk.ProviderMetadata,
			title: chunk.Title, toolMetadata: chunk.ToolMetadata}, provider.IsTrue(chunk.Dynamic))
		write()
	case ChunkToolInputError:
		existing := s.findToolPart(func(p *UIMessagePart) bool { return p.IsToolUIPart() && p.ToolCallID == chunk.ToolCallID })
		dynamic := provider.IsTrue(chunk.Dynamic)
		if existing != nil {
			dynamic = existing.Type == "dynamic-tool"
		}
		et := chunk.ErrorText
		u := toolUpdate{toolCallID: chunk.ToolCallID, toolName: chunk.ToolName, state: ToolStateOutputError,
			errorText: &et, providerExecuted: chunk.ProviderExecuted, providerMetadata: chunk.ProviderMetadata,
			toolMetadata: chunk.ToolMetadata}
		if dynamic {
			u.input = chunk.Input
		} else {
			u.rawInput = chunk.Input
		}
		s.updateToolPart(u, dynamic)
		write()
	case ChunkToolApprovalRequest:
		p, err := s.getToolInvocation(chunk.ToolCallID)
		if err != nil {
			return err
		}
		p.State = ToolStateApprovalRequested
		a := &UIToolApproval{ID: chunk.ApprovalID, Signature: chunk.Signature}
		if provider.IsTrue(chunk.IsAutomatic) {
			a.IsAutomatic = provider.Bool(true)
		}
		p.Approval = a
		write()
	case ChunkToolApprovalResponse:
		p := s.findToolPart(func(p *UIMessagePart) bool {
			return p.IsToolUIPart() && p.Approval != nil && p.Approval.ID == chunk.ApprovalID
		})
		if p == nil {
			return &UIMessageStreamError{ChunkType: "tool-approval-response", ChunkID: chunk.ApprovalID,
				Message: `No tool invocation found for approval ID "` + chunk.ApprovalID + `".`}
		}
		old := p.Approval
		p.State = ToolStateApprovalResponded
		approved := chunk.Approved
		a := &UIToolApproval{ID: chunk.ApprovalID, Approved: &approved, Reason: chunk.Reason, Signature: old.Signature}
		if provider.IsTrue(old.IsAutomatic) {
			a.IsAutomatic = provider.Bool(true)
		}
		p.Approval = a
		if chunk.ProviderExecuted != nil {
			p.ProviderExecuted = chunk.ProviderExecuted
		}
		if chunk.ProviderMetadata != nil {
			p.CallProviderMetadata = chunk.ProviderMetadata
		}
		write()
	case ChunkToolOutputDenied:
		p, err := s.getToolInvocation(chunk.ToolCallID)
		if err != nil {
			return err
		}
		p.State = ToolStateOutputDenied
		write()
	case ChunkToolOutputAvailable, ChunkToolOutputError:
		p, err := s.getToolInvocation(chunk.ToolCallID)
		if err != nil {
			return err
		}
		dynamic := p.Type == "dynamic-tool"
		u := toolUpdate{toolCallID: chunk.ToolCallID, toolName: p.GetToolName(), input: p.Input,
			providerExecuted: chunk.ProviderExecuted, providerMetadata: chunk.ProviderMetadata,
			title: p.Title, toolMetadata: p.ToolMetadata}
		if chunk.Type == ChunkToolOutputAvailable {
			u.state = ToolStateOutputAvailable
			u.output = chunk.Output
			if u.output == nil {
				u.output = JSNull
			}
			u.preliminary = chunk.Preliminary
		} else {
			u.state = ToolStateOutputError
			et := chunk.ErrorText
			u.errorText = &et
			if !dynamic {
				u.rawInput = p.RawInput
			}
		}
		s.updateToolPart(u, dynamic)
		write()
	case ChunkStartStep:
		s.Message.Parts = append(parts(), UIMessagePart{Type: "step-start"})
	case ChunkFinishStep:
		s.activeTextParts = map[string]int{}
		s.activeReasoningParts = map[string]int{}
	case ChunkStart:
		if chunk.MessageID != nil {
			s.Message.ID = *chunk.MessageID
		}
		s.updateMessageMetadata(chunk.MessageMetadata)
		if chunk.MessageID != nil || !isNullish(chunk.MessageMetadata) {
			write()
		}
	case ChunkFinish:
		if chunk.FinishReason != "" {
			s.FinishReason = chunk.FinishReason
		}
		s.updateMessageMetadata(chunk.MessageMetadata)
		if !isNullish(chunk.MessageMetadata) {
			write()
		}
	case ChunkMessageMetadata:
		s.updateMessageMetadata(chunk.MessageMetadata)
		if !isNullish(chunk.MessageMetadata) {
			write()
		}
	case ChunkError:
		if opts.OnError != nil {
			opts.OnError(errors.New(chunk.ErrorText))
		}
	default:
		if !chunk.IsDataUIMessageChunk() {
			break
		}
		if provider.IsTrue(chunk.Transient) {
			if opts.OnData != nil {
				opts.OnData(chunk)
			}
			break
		}
		var existing *UIMessagePart
		if chunk.DataID != nil {
			existing = s.findToolPart(func(p *UIMessagePart) bool {
				return p.Type == chunk.Type && p.DataID != nil && *p.DataID == *chunk.DataID
			})
		}
		data := chunk.Data
		if data == nil {
			data = JSNull
		}
		if existing != nil {
			existing.Data = data
		} else {
			np := UIMessagePart{Type: chunk.Type, DataID: chunk.DataID, Data: data}
			if chunk.Transient != nil {
				// ai pushes the chunk object itself, so transient:false stays.
				np.Extra = jsjson.Obj("transient", *chunk.Transient)
			}
			s.Message.Parts = append(parts(), np)
		}
		if opts.OnData != nil {
			opts.OnData(chunk)
		}
		write()
	}
	return nil
}
