package hermes

// Port of the Hermes stream parser (@ai-sdk-tool/parser 5.1.4,
// hermes-protocol.ts createStreamParser and hermes-stream-lifecycle.ts) with
// Alma's options: the default <tool_call> delimiters, no onError, no raw
// text fallback for a call that fails to parse.
//
// The JS schedules streaming tool-input progress with setTimeout; here a
// scheduled progress runs before the next upstream part is processed (the
// point where the timer would have fired between two network reads), if it
// is still current. Progress only adds tool-input deltas; the tool-call
// part and its input never depend on it.

import (
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/ai/provider"
)

const (
	toolCallStart = "<tool_call>"
	toolCallEnd   = "</tool_call>"
)

type activeToolInput struct {
	id           string
	toolName     string
	emittedInput string
}

type pendingProgress struct {
	version      int
	toolCallJson string
}

type hermesStreamState struct {
	tools []Tool

	isInsideToolCall    bool
	buffer              string
	currentToolCallJson string
	currentTextID       string
	hasEmittedTextStart bool
	activeToolInput     *activeToolInput
	progressVersion     int
	pending             *pendingProgress

	out []provider.StreamPart
}

func (s *hermesStreamState) enqueue(p provider.StreamPart) { s.out = append(s.out, p) }

// getPotentialStartIndex returns -1 for JS null.
func getPotentialStartIndex(text, searched string) int {
	if len(searched) == 0 {
		return -1
	}
	if i := indexOf(text, searched); i != -1 {
		return i
	}
	// The searched tags are ASCII: a partial match is a byte suffix of text
	// that is a prefix of searched.
	for i := max(0, len(text)-len(searched)+1); i < len(text); i++ {
		if text[i:] == searched[:len(text)-i] {
			return i
		}
	}
	return -1
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// ---- lifecycle ----

func (s *hermesStreamState) ensureToolInputStart(toolName string) {
	if s.activeToolInput == nil {
		id := generateToolCallId()
		s.activeToolInput = &activeToolInput{id: id, toolName: toolName}
		s.enqueue(provider.StreamPart{Type: "tool-input-start", ID: id, ToolName: toolName})
	}
}

const toolInputDeltaChunkChars = 512

// utf16Prefix is the longest prefix of s within n UTF-16 units that ends on
// a character boundary.
func utf16Prefix(s string, n int) string {
	units := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if w < 0 {
			w = 1
		}
		if units+w > n {
			return s[:i]
		}
		units += w
	}
	return s
}

func (s *hermesStreamState) emitDelta(id string, st *activeToolInput, next string) bool {
	if len(next) < len(st.emittedInput) || next[:len(st.emittedInput)] != st.emittedInput {
		return false
	}
	delta := next[len(st.emittedInput):]
	if delta == "" {
		return false
	}
	s.enqueue(provider.StreamPart{Type: "tool-input-delta", ID: id, Delta: delta})
	st.emittedInput = next
	return true
}

// emitToolInputDelta is emitToolInputProgressDelta in "full-json" mode
// (emitChunkedPrefixDelta with the default 512-unit chunks).
func (s *hermesStreamState) emitToolInputDelta(fullInput string) {
	st := s.activeToolInput
	if st == nil {
		return
	}
	emitted := utf16Len(st.emittedInput)
	growth := utf16Len(fullInput) - emitted
	if growth <= 0 {
		return
	}
	if growth <= toolInputDeltaChunkChars {
		s.emitDelta(st.id, st, fullInput)
		return
	}
	total := utf16Len(fullInput)
	for cursor := emitted + toolInputDeltaChunkChars; cursor < total; cursor += toolInputDeltaChunkChars {
		if !s.emitDelta(st.id, st, utf16Prefix(fullInput, cursor)) {
			return
		}
	}
	s.emitDelta(st.id, st, fullInput)
}

func (s *hermesStreamState) emitStreamingToolInputProgress(toolCallJson string) bool {
	progress := extractStreamingToolCallProgress(toolCallJson)
	if progress.toolName == "" || !progress.argumentsComplete {
		return false
	}
	name, args, err := parseToolCallRecord(toolCallJson)
	if err != nil || hasPrototypeSensitiveKeyInJsonLikeObject(toolCallJson) {
		return false
	}
	policyArgs, ok, err := applyToolArgumentKeyPolicy(name, args, s.tools)
	if err != nil || !ok {
		return false
	}
	input, err := stringifyToolInputWithSchema(name, policyArgs, s.tools, canonicalizeToolInput)
	if err != nil {
		return false
	}
	s.ensureToolInputStart(name)
	s.emitToolInputDelta(input)
	return true
}

func (s *hermesStreamState) scheduleStreamingToolInputProgress() {
	s.progressVersion++
	s.pending = &pendingProgress{version: s.progressVersion, toolCallJson: s.currentToolCallJson}
}

// runPendingProgress is the scheduled timer firing.
func (s *hermesStreamState) runPendingProgress() {
	p := s.pending
	s.pending = nil
	if p == nil || !s.isInsideToolCall || s.progressVersion != p.version || s.currentToolCallJson != p.toolCallJson {
		return
	}
	s.emitStreamingToolInputProgress(p.toolCallJson)
}

func (s *hermesStreamState) closeToolInput() {
	if s.activeToolInput == nil {
		return
	}
	s.enqueue(provider.StreamPart{Type: "tool-input-end", ID: s.activeToolInput.id})
	s.activeToolInput = nil
}

func (s *hermesStreamState) emitResolvedToolCall(toolName, input string) {
	s.ensureToolInputStart(toolName)
	s.emitToolInputDelta(input)
	id := s.activeToolInput.id
	s.closeToolInput()
	s.enqueue(provider.StreamPart{Type: "tool-call", ToolCallID: id, ToolName: toolName, Input: input})
}

func (s *hermesStreamState) emitToolCallFromParsed(name string, args any) error {
	s.closeTextBlock()
	input, err := stringifyToolInputWithSchema(name, args, s.tools, canonicalizeToolInput)
	if err != nil {
		return err
	}
	s.emitResolvedToolCall(name, input)
	return nil
}

func (s *hermesStreamState) flushBuffer() {
	if s.buffer == "" {
		return
	}
	if s.currentTextID == "" {
		s.currentTextID = generateId()
		s.enqueue(provider.StreamPart{Type: "text-start", ID: s.currentTextID})
		s.hasEmittedTextStart = true
	}
	s.enqueue(provider.StreamPart{Type: "text-delta", ID: s.currentTextID, Delta: s.buffer})
	s.buffer = ""
}

func (s *hermesStreamState) closeTextBlock() {
	if s.currentTextID != "" && s.hasEmittedTextStart {
		s.enqueue(provider.StreamPart{Type: "text-end", ID: s.currentTextID})
		s.currentTextID = ""
		s.hasEmittedTextStart = false
	}
}

func (s *hermesStreamState) salvageIncompleteToolCalls(raw string) bool {
	arrayRecovery := recoverCompleteCallArrayBeforePartialEnd(raw, toolCallEnd, s.tools)
	calls := arrayRecovery.recoveredCalls
	if !arrayRecovery.matchedArrayShape {
		calls = recoverKnownToolCallsFromText(raw, s.tools)
	}
	if len(calls) == 0 {
		return false
	}
	s.closeTextBlock()
	for _, c := range calls {
		s.emitResolvedToolCall(c.toolName, c.input)
	}
	s.currentToolCallJson = ""
	s.isInsideToolCall = false
	return true
}

func (s *hermesStreamState) emitIncompleteToolCall(trailing string) {
	if s.currentToolCallJson == "" && trailing == "" {
		s.isInsideToolCall = false
		return
	}
	if s.currentToolCallJson != "" {
		if s.tryEmitCompleteIncomplete() {
			s.currentToolCallJson = ""
			s.isInsideToolCall = false
			return
		}
	}
	raw := s.currentToolCallJson + trailing
	if s.salvageIncompleteToolCalls(raw) {
		return
	}
	s.closeToolInput()
	s.currentToolCallJson = ""
	s.isInsideToolCall = false
}

// tryEmitCompleteIncomplete is emitIncompleteToolCall's try block: true when
// it emitted the call. A throw after output was enqueued keeps that output,
// as the JS controller does.
func (s *hermesStreamState) tryEmitCompleteIncomplete() bool {
	name, args, err := parseToolCallRecord(s.currentToolCallJson)
	if err != nil || hasPrototypeSensitiveKeyInJsonLikeObject(s.currentToolCallJson) {
		return false
	}
	policyArgs, ok, err := applyToolArgumentKeyPolicy(name, args, s.tools)
	if err != nil || !ok {
		return false
	}
	return s.emitToolCallFromParsed(name, policyArgs) == nil
}

func (s *hermesStreamState) handleFinishChunk(chunk provider.StreamPart) {
	if s.isInsideToolCall {
		trailing := s.buffer
		s.buffer = ""
		s.emitIncompleteToolCall(trailing)
	} else if s.buffer != "" {
		s.flushBuffer()
	}
	s.closeTextBlock()
	s.enqueue(chunk)
}

// ---- protocol ----

func (s *hermesStreamState) publishText(text string) {
	if s.isInsideToolCall {
		s.closeTextBlock()
		s.currentToolCallJson += text
	} else if text != "" {
		if s.currentTextID == "" {
			s.currentTextID = generateId()
			s.enqueue(provider.StreamPart{Type: "text-start", ID: s.currentTextID})
			s.hasEmittedTextStart = true
		}
		s.enqueue(provider.StreamPart{Type: "text-delta", ID: s.currentTextID, Delta: text})
	}
}

func (s *hermesStreamState) emitToolCall() {
	resolved, err := resolveToolCall(s.currentToolCallJson, s.tools)
	if err == nil {
		s.closeTextBlock()
		s.emitResolvedToolCall(resolved.toolName, resolved.input)
		return
	}
	if !isArgumentKeyPolicyError(err) {
		if calls := recoverKnownToolCallsFromText(s.currentToolCallJson, s.tools); len(calls) > 0 {
			s.closeTextBlock()
			for _, c := range calls {
				s.emitResolvedToolCall(c.toolName, c.input)
			}
			return
		}
	}
	s.closeToolInput()
}

func (s *hermesStreamState) processTagMatch() {
	if s.isInsideToolCall {
		s.emitToolCall()
		s.currentToolCallJson = ""
		s.isInsideToolCall = false
	} else {
		s.currentToolCallJson = ""
		s.isInsideToolCall = true
		s.activeToolInput = nil
	}
}

func (s *hermesStreamState) recoverNestedStreamingToolCall(jsonSoFar string, nestedStartIndex, startIndex int) {
	if call, ok := recoverCompleteKnownCallBeforeNestedStart(jsonSoFar[:nestedStartIndex], s.tools); ok {
		s.closeTextBlock()
		s.emitResolvedToolCall(call.toolName, call.input)
	} else {
		s.closeToolInput()
	}
	s.currentToolCallJson = ""
	s.isInsideToolCall = false
	s.buffer = jsonSoFar[nestedStartIndex:] + toolCallEnd + s.buffer[startIndex+len(toolCallEnd):]
}

func (s *hermesStreamState) processInsideToolCallBoundary() bool {
	currentLength := len(s.currentToolCallJson)
	combined := s.currentToolCallJson + s.buffer
	b, ok := findToolCallBoundaryOutsideRjsonSyntax(combined, 0, toolCallStart, toolCallEnd)
	if !ok {
		return false
	}
	rel := b.endIdx - currentLength
	if rel < 0 {
		return false
	}
	if b.kind == "nested" {
		s.recoverNestedStreamingToolCall(combined[:b.endIdx], b.nestedStartIndex, rel)
		return true
	}
	s.publishText(s.buffer[:rel])
	s.buffer = s.buffer[rel+len(toolCallEnd):]
	s.processTagMatch()
	return true
}

func (s *hermesStreamState) processBufferTags() {
	for s.isInsideToolCall {
		if !s.processInsideToolCallBoundary() {
			return
		}
	}
	idx := getPotentialStartIndex(s.buffer, toolCallStart)
	for idx != -1 {
		if idx+len(toolCallStart) > len(s.buffer) {
			break
		}
		s.publishText(s.buffer[:idx])
		s.buffer = s.buffer[idx+len(toolCallStart):]
		s.processTagMatch()
		for s.isInsideToolCall {
			if !s.processInsideToolCallBoundary() {
				return
			}
		}
		idx = getPotentialStartIndex(s.buffer, toolCallStart)
	}
}

func (s *hermesStreamState) handlePartialTag() {
	if s.isInsideToolCall {
		idx := getPotentialStartIndex(s.buffer, toolCallEnd)
		if idx != -1 && idx+len(toolCallEnd) > len(s.buffer) {
			s.publishText(s.buffer[:idx])
			s.scheduleStreamingToolInputProgress()
			s.buffer = s.buffer[idx:]
		} else {
			s.publishText(s.buffer)
			s.scheduleStreamingToolInputProgress()
			s.buffer = ""
		}
		return
	}
	idx := getPotentialStartIndex(s.buffer, toolCallStart)
	if idx != -1 && idx+len(toolCallStart) > len(s.buffer) {
		s.publishText(s.buffer[:idx])
		s.buffer = s.buffer[idx:]
	} else {
		s.publishText(s.buffer)
		s.buffer = ""
	}
}

// push runs one upstream part through the parser and returns what it emits.
func (s *hermesStreamState) push(chunk provider.StreamPart) []provider.StreamPart {
	s.out = s.out[:0]
	s.runPendingProgress()
	switch chunk.Type {
	case provider.StreamFinish:
		s.handleFinishChunk(chunk)
	case provider.StreamTextStart, provider.StreamTextEnd:
	case provider.StreamTextDelta:
		s.buffer += chunk.Delta
		s.processBufferTags()
		s.handlePartialTag()
	default:
		s.enqueue(chunk)
	}
	return s.out
}

// end is the stream closing without a finish part: TransformStream has no
// flush here, so a held buffer is dropped, as in the JS.
func (s *hermesStreamState) end() []provider.StreamPart {
	s.out = s.out[:0]
	s.runPendingProgress()
	return s.out
}

var _ = utf8.RuneError
