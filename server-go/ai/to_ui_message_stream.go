package ai

import (
	"iter"
	"sync"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// UIMessageStreamOnEndEvent is the onEnd/onFinish event.
type UIMessageStreamOnEndEvent struct {
	Messages        []UIMessage
	IsContinuation  bool
	IsAborted       bool
	ResponseMessage UIMessage
	FinishReason    string // "" = undefined
}

// UIMessageStreamOnStepEndEvent is the onStepEnd/onStepFinish event.
type UIMessageStreamOnStepEndEvent struct {
	Messages        []UIMessage
	IsContinuation  bool
	ResponseMessage UIMessage
}

// UIMessageStreamOptions are ai's UIMessageStreamOptions.
type UIMessageStreamOptions struct {
	Tools *ToolSet
	// SendReasoning defaults to true.
	SendReasoning *bool
	SendSources   bool
	// SendStart and SendFinish default to true.
	SendStart  *bool
	SendFinish *bool
	// OnError maps errors to the errorText sent to the client; the default
	// hides details ("An error occurred.").
	OnError func(err any) string
	// MessageMetadata returns metadata for a part (nil = none).
	MessageMetadata func(part StreamPart) any
	// OriginalMessages (non-nil, even empty) enables GenerateMessageID
	// response ids and continuation of a trailing assistant message.
	OriginalMessages  []UIMessage
	GenerateMessageID func() string
	// OnEnd (alias OnFinish) runs once when the stream ends or is cancelled.
	OnEnd    func(UIMessageStreamOnEndEvent)
	OnFinish func(UIMessageStreamOnEndEvent)
}

func defaultUIOnError(any) string { return "An error occurred." }

func boolDefault(b *bool, def bool) bool {
	if b == nil {
		return def
	}
	return *b
}

// getResponseUIMessageID mirrors getResponseUIMessageId.
func getResponseUIMessageID(original []UIMessage, gen func() string) *string {
	if original == nil {
		return nil
	}
	if n := len(original); n > 0 && original[n-1].Role == "assistant" {
		id := original[n-1].ID
		return &id
	}
	id := gen()
	return &id
}

// ToUIMessageChunkOptions configures ToUIMessageChunk.
type ToUIMessageChunkOptions struct {
	Tools             *ToolSet
	SendReasoning     bool
	SendSources       bool
	SendStart         bool
	SendFinish        bool
	OnError           func(err any) string
	MessageMetadata   any
	ResponseMessageID *string
}

func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ToUIMessageChunk mirrors toUIMessageChunk; ok is false for parts that
// produce no chunk.
func ToUIMessageChunk(part StreamPart, o ToUIMessageChunkOptions) (UIMessageChunk, bool) {
	onError := o.OnError
	if onError == nil {
		onError = defaultUIOnError
	}
	isDynamic := func() *bool {
		t := o.Tools.Get(part.ToolName)
		if t == nil {
			return part.Dynamic
		}
		if t.IsDynamic() {
			return provider.Bool(true)
		}
		return nil
	}
	pm := part.ProviderMetadata
	switch part.Type {
	case "text-start", "text-end":
		return UIMessageChunk{Type: part.Type, ID: part.ID, ProviderMetadata: pm}, true
	case "text-delta":
		return UIMessageChunk{Type: part.Type, ID: part.ID, Delta: part.Text, ProviderMetadata: pm}, true
	case "reasoning-start", "reasoning-end":
		if !o.SendReasoning {
			return UIMessageChunk{}, false
		}
		return UIMessageChunk{Type: part.Type, ID: part.ID, ProviderMetadata: pm}, true
	case "reasoning-delta":
		if !o.SendReasoning {
			return UIMessageChunk{}, false
		}
		return UIMessageChunk{Type: part.Type, ID: part.ID, Delta: part.Text, ProviderMetadata: pm}, true
	case "file", "reasoning-file":
		if part.Type == "reasoning-file" && !o.SendReasoning {
			return UIMessageChunk{}, false
		}
		var mt, b64 string
		if part.File != nil {
			mt, b64 = part.File.MediaType, part.File.Base64
		}
		return UIMessageChunk{Type: part.Type, MediaType: mt, URL: "data:" + mt + ";base64," + b64, ProviderMetadata: pm}, true
	case "source":
		if !o.SendSources {
			return UIMessageChunk{}, false
		}
		switch part.SourceType {
		case "url":
			return UIMessageChunk{Type: ChunkSourceURL, SourceID: part.ID, URL: part.URL, Title: strPtrOrNil(part.Title), ProviderMetadata: pm}, true
		case "document":
			t := part.Title
			return UIMessageChunk{Type: ChunkSourceDocument, SourceID: part.ID, MediaType: part.MediaType, Title: &t,
				Filename: strPtrOrNil(part.Filename), ProviderMetadata: pm}, true
		}
		return UIMessageChunk{}, false
	case "custom":
		return UIMessageChunk{Type: ChunkCustom, Kind: part.Kind, ProviderMetadata: pm}, true
	case "tool-input-start":
		return UIMessageChunk{Type: ChunkToolInputStart, ToolCallID: part.ID, ToolName: part.ToolName,
			ProviderExecuted: part.ProviderExecuted, ProviderMetadata: pm, ToolMetadata: part.ToolMetadata,
			Dynamic: isDynamic(), Title: strPtrOrNil(part.Title)}, true
	case "tool-input-delta":
		return UIMessageChunk{Type: ChunkToolInputDelta, ToolCallID: part.ID, InputTextDelta: part.Delta}, true
	case "tool-call":
		c := UIMessageChunk{Type: ChunkToolInputAvailable, ToolCallID: part.ToolCallID, ToolName: part.ToolName,
			Input: fromJSValue(part.Input), ProviderExecuted: part.ProviderExecuted, ProviderMetadata: pm,
			ToolMetadata: part.ToolMetadata, Dynamic: isDynamic(), Title: strPtrOrNil(part.Title)}
		if part.Invalid {
			c.Type = ChunkToolInputError
			c.ErrorText = onError(part.Error)
		}
		return c, true
	case "tool-approval-request":
		c := UIMessageChunk{Type: ChunkToolApprovalRequest, ApprovalID: part.ApprovalID, IsAutomatic: part.IsAutomatic,
			Signature: strPtrOrNil(part.Signature)}
		if part.ToolCall != nil {
			c.ToolCallID = part.ToolCall.ToolCallID
		}
		return c, true
	case "tool-approval-response":
		return UIMessageChunk{Type: ChunkToolApprovalResponse, ApprovalID: part.ApprovalID,
			Approved: provider.IsTrue(part.Approved), Reason: part.Reason, ProviderExecuted: part.ProviderExecuted}, true
	case "tool-result":
		return UIMessageChunk{Type: ChunkToolOutputAvailable, ToolCallID: part.ToolCallID, Output: fromJSValue(part.Output),
			ProviderExecuted: part.ProviderExecuted, ProviderMetadata: pm, ToolMetadata: part.ToolMetadata,
			Preliminary: boolPtrIf(part.Preliminary), Dynamic: isDynamic()}, true
	case "tool-error":
		var et string
		if provider.IsTrue(part.ProviderExecuted) {
			if s, ok := part.Error.(string); ok {
				et = s
			} else {
				et = jsjson.MarshalString(toJSONValueForStringify(part.Error))
			}
		} else {
			et = onError(part.Error)
		}
		return UIMessageChunk{Type: ChunkToolOutputError, ToolCallID: part.ToolCallID, ErrorText: et,
			ProviderExecuted: part.ProviderExecuted, ProviderMetadata: pm, ToolMetadata: part.ToolMetadata,
			Dynamic: isDynamic()}, true
	case "tool-output-denied":
		return UIMessageChunk{Type: ChunkToolOutputDenied, ToolCallID: part.ToolCallID}, true
	case "error":
		return UIMessageChunk{Type: ChunkError, ErrorText: onError(part.Error)}, true
	case "start-step", "finish-step":
		return UIMessageChunk{Type: part.Type}, true
	case "start":
		if !o.SendStart {
			return UIMessageChunk{}, false
		}
		return UIMessageChunk{Type: ChunkStart, MessageMetadata: nonNullish(o.MessageMetadata), MessageID: o.ResponseMessageID}, true
	case "finish":
		if !o.SendFinish {
			return UIMessageChunk{}, false
		}
		return UIMessageChunk{Type: ChunkFinish, FinishReason: part.FinishReason, MessageMetadata: nonNullish(o.MessageMetadata)}, true
	case "abort":
		return UIMessageChunk{Type: ChunkAbort, Reason: part.Reason}, true
	}
	// tool-input-end, raw
	return UIMessageChunk{}, false
}

func boolPtrIf(b bool) *bool {
	if !b {
		return nil
	}
	return provider.Bool(true)
}

func nonNullish(v any) any {
	if isNullish(v) {
		return nil
	}
	return v
}

// toJSONValueForStringify is what JSON.stringify sees for a tool error.
func toJSONValueForStringify(v any) any {
	if _, ok := v.(error); ok {
		return jsjson.NewObject()
	}
	if v == nil {
		return nil
	}
	return v
}

// ToUIMessageStream mirrors the standalone toUIMessageStream: it converts
// streamText's full stream into UI message chunks. A non-nil error is the
// final element (a protocol violation found while tracking the message for
// OnEnd).
func ToUIMessageStream(stream iter.Seq[StreamPart], opts UIMessageStreamOptions) iter.Seq2[UIMessageChunk, error] {
	onError := opts.OnError
	if onError == nil {
		onError = defaultUIOnError
	}
	var responseMessageID *string
	if opts.GenerateMessageID != nil {
		responseMessageID = getResponseUIMessageID(opts.OriginalMessages, opts.GenerateMessageID)
	}
	co := ToUIMessageChunkOptions{Tools: opts.Tools, SendReasoning: boolDefault(opts.SendReasoning, true),
		SendSources: opts.SendSources, SendStart: boolDefault(opts.SendStart, true),
		SendFinish: boolDefault(opts.SendFinish, true), OnError: onError, ResponseMessageID: responseMessageID}
	chunks := func(yield func(UIMessageChunk, error) bool) {
		for part := range stream {
			var md any
			if opts.MessageMetadata != nil {
				md = opts.MessageMetadata(part)
			}
			o := co
			o.MessageMetadata = md
			if c, ok := ToUIMessageChunk(part, o); ok {
				if !yield(c, nil) {
					return
				}
			}
			if !isNullish(md) && part.Type != "start" && part.Type != "finish" {
				if !yield(UIMessageChunk{Type: ChunkMessageMetadata, MessageMetadata: md}, nil) {
					return
				}
			}
		}
	}
	messageID := responseMessageID
	if messageID == nil && opts.GenerateMessageID != nil {
		id := opts.GenerateMessageID()
		messageID = &id
	}
	onEnd := opts.OnEnd
	if onEnd == nil {
		onEnd = opts.OnFinish
	}
	return HandleUIMessageStreamFinish(chunks, HandleUIMessageStreamFinishOptions{MessageID: messageID,
		OriginalMessages: opts.OriginalMessages, OnEnd: onEnd, OnError: onError})
}

// HandleUIMessageStreamFinishOptions configures HandleUIMessageStreamFinish.
type HandleUIMessageStreamFinishOptions struct {
	MessageID        *string
	OriginalMessages []UIMessage
	OnError          func(err any) string
	OnStepEnd        func(UIMessageStreamOnStepEndEvent)
	OnEnd            func(UIMessageStreamOnEndEvent)
}

// HandleUIMessageStreamFinish mirrors handleUIMessageStreamFinish: it fills
// in start.messageId and, when OnEnd/OnStepEnd are set, tracks the response
// message to report it. OnEnd also runs when the consumer stops early
// (stream cancel).
func HandleUIMessageStreamFinish(stream iter.Seq2[UIMessageChunk, error], opts HandleUIMessageStreamFinishOptions) iter.Seq2[UIMessageChunk, error] {
	messageID := opts.MessageID
	var lastMessage *UIMessage
	if n := len(opts.OriginalMessages); n > 0 && opts.OriginalMessages[n-1].Role == "assistant" {
		lastMessage = &opts.OriginalMessages[n-1]
		id := lastMessage.ID
		messageID = &id
	}
	return func(yield func(UIMessageChunk, error) bool) {
		isAborted := false
		injected := func(yield func(UIMessageChunk, error) bool) {
			for c, err := range stream {
				if err == nil {
					if c.Type == ChunkStart && c.MessageID == nil && messageID != nil {
						id := *messageID
						c.MessageID = &id
					}
					if c.Type == ChunkAbort {
						isAborted = true
					}
				}
				if !yield(c, err) || err != nil {
					return
				}
			}
		}
		if opts.OnEnd == nil && opts.OnStepEnd == nil {
			injected(yield)
			return
		}
		var lm *UIMessage
		id := ""
		if messageID != nil {
			id = *messageID
		}
		if lastMessage != nil {
			c := lastMessage.Clone()
			lm = &c
		}
		state := CreateStreamingUIMessageState(lm, id)
		messagesWith := func(isContinuation bool, msg UIMessage) []UIMessage {
			prev := opts.OriginalMessages
			if isContinuation {
				prev = prev[:len(prev)-1]
			}
			out := append(append([]UIMessage{}, prev...), msg)
			return out
		}
		isCont := func() bool { return lastMessage != nil && state.Message.ID == lastMessage.ID }
		endCalled := false
		callOnEnd := func() {
			if endCalled || opts.OnEnd == nil {
				return
			}
			endCalled = true
			c := isCont()
			opts.OnEnd(UIMessageStreamOnEndEvent{IsAborted: isAborted, IsContinuation: c,
				ResponseMessage: state.Message, Messages: messagesWith(c, state.Message), FinishReason: state.FinishReason})
		}
		defer callOnEnd()
		popts := ProcessUIMessageStreamOptions{State: state, OnError: func(err error) {
			if opts.OnError != nil {
				opts.OnError(err)
			}
		}}
		for c, err := range ProcessUIMessageStream(injected, popts) {
			if err != nil {
				// the stream errors: neither flush nor cancel runs onEnd.
				endCalled = true
				yield(c, err)
				return
			}
			if c.Type == ChunkFinishStep && opts.OnStepEnd != nil {
				func() {
					defer func() {
						if r := recover(); r != nil && opts.OnError != nil {
							opts.OnError(r)
						}
					}()
					cont := isCont()
					opts.OnStepEnd(UIMessageStreamOnStepEndEvent{IsContinuation: cont,
						ResponseMessage: state.Message.Clone(), Messages: messagesWith(cont, state.Message.Clone())})
				}()
			}
			if !yield(c, nil) {
				return
			}
		}
	}
}

// UIMessageStreamWriter is the writer passed to CreateUIMessageStream's
// Execute. It is safe for concurrent use.
type UIMessageStreamWriter struct {
	mu      sync.Mutex
	closed  bool
	ch      chan UIMessageChunk
	wg      *sync.WaitGroup
	OnError func(err any) string
}

// Write enqueues a chunk (dropped once the stream is closed).
func (w *UIMessageStreamWriter) Write(c UIMessageChunk) {
	w.mu.Lock()
	closed := w.closed
	w.mu.Unlock()
	if closed {
		return
	}
	defer func() { _ = recover() }() // send on a closed channel: safeEnqueue
	w.ch <- c
}

// Merge forwards another UI message stream; a stream error becomes an
// error chunk.
func (w *UIMessageStreamWriter) Merge(stream iter.Seq2[UIMessageChunk, error]) {
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		for c, err := range stream {
			if err != nil {
				w.Write(UIMessageChunk{Type: ChunkError, ErrorText: w.OnError(err)})
				return
			}
			w.Write(c)
		}
	}()
}

// CreateUIMessageStreamOptions configures CreateUIMessageStream.
type CreateUIMessageStreamOptions struct {
	// Execute writes chunks; returning an error (or panicking) enqueues an
	// error chunk. The stream closes once Execute and all merges are done.
	Execute          func(w *UIMessageStreamWriter) error
	OnError          func(err any) string
	OriginalMessages []UIMessage
	OnStepEnd        func(UIMessageStreamOnStepEndEvent)
	OnEnd            func(UIMessageStreamOnEndEvent)
	// GenerateID defaults to providerutils' generateId.
	GenerateID func() string
}

// CreateUIMessageStream mirrors createUIMessageStream. Execute runs on its
// own goroutine when the stream is first iterated; the stream can be
// iterated once.
func CreateUIMessageStream(opts CreateUIMessageStreamOptions) iter.Seq2[UIMessageChunk, error] {
	onError := opts.OnError
	if onError == nil {
		onError = defaultUIOnError
	}
	gen := opts.GenerateID
	if gen == nil {
		gen = providerutils.CreateIDGenerator("", 16)
	}
	id := gen()
	src := func(yield func(UIMessageChunk, error) bool) {
		w := &UIMessageStreamWriter{ch: make(chan UIMessageChunk), wg: &sync.WaitGroup{}, OnError: onError}
		w.wg.Add(1)
		go func() {
			defer w.wg.Done()
			defer func() {
				if r := recover(); r != nil {
					w.Write(UIMessageChunk{Type: ChunkError, ErrorText: onError(r)})
				}
			}()
			if opts.Execute == nil {
				return
			}
			if err := opts.Execute(w); err != nil {
				w.Write(UIMessageChunk{Type: ChunkError, ErrorText: onError(err)})
			}
		}()
		go func() {
			w.wg.Wait()
			w.mu.Lock()
			w.closed = true
			w.mu.Unlock()
			close(w.ch)
		}()
		defer func() {
			// consumer stopped: drain so writers never block.
			w.mu.Lock()
			w.closed = true
			w.mu.Unlock()
			go func() {
				for range w.ch {
				}
			}()
		}()
		for c := range w.ch {
			if !yield(c, nil) {
				return
			}
		}
	}
	return HandleUIMessageStreamFinish(src, HandleUIMessageStreamFinishOptions{MessageID: &id,
		OriginalMessages: opts.OriginalMessages, OnStepEnd: opts.OnStepEnd, OnEnd: opts.OnEnd, OnError: onError})
}
