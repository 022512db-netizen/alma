package anthropic

import (
	"context"
	"errors"
	"iter"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

type streamBlock struct {
	typ        string // text | reasoning | tool-call
	toolCallID string
	toolName   string
	input      string
	firstDelta bool
	caller     *jsjson.Object
}

var knownBlockTypes = map[string]bool{
	"text": true, "thinking": true, "tool_use": true, "redacted_thinking": true, "server_tool_use": true,
	"web_fetch_tool_result": true, "web_search_tool_result": true, "code_execution_tool_result": true,
	"text_editor_code_execution_tool_result": true, "bash_code_execution_tool_result": true,
	"tool_search_tool_result": true, "advisor_tool_result": true, "mcp_tool_use": true,
	"mcp_tool_result": true, "compaction": true, "fallback": true,
}

var knownDeltaTypes = map[string]bool{
	"text_delta": true, "thinking_delta": true, "signature_delta": true, "compaction_delta": true,
	"input_json_delta": true, "citations_delta": true,
}

// streamState is the doStream TransformStream state.
type streamState struct {
	a               *callArgs
	includeRaw      bool
	finish          provider.FinishReason
	usage           *jsjson.Object
	rawUsage        *jsjson.Object
	stopSequence    any
	stopDetails     any
	container       any
	contextMgmt     any
	isJSONFromTool  bool
	blocks          map[float64]*streamBlock
	blockType       string
	warnings        []provider.Warning
}

func newStreamState(a *callArgs, includeRaw bool) *streamState {
	return &streamState{
		a: a, includeRaw: includeRaw,
		finish: provider.FinishReason{Unified: provider.FinishOther},
		usage: jsjson.Obj("input_tokens", 0.0, "output_tokens", 0.0, "cache_creation_input_tokens", 0.0,
			"cache_read_input_tokens", 0.0, "iterations", nil),
		stopSequence: nil, stopDetails: jsjson.Undefined, container: nil, contextMgmt: nil,
		blocks: map[float64]*streamBlock{},
	}
}

func idx(v float64) string { return jsjson.FormatNumber(v) }

func typeErr(raw any, msg string) provider.StreamPart {
	return provider.StreamPart{Type: provider.StreamError, Error: &provider.TypeValidationError{Value: raw, Cause: errors.New(msg)}}
}

// validChunk is a light structural check standing in for anthropicChunkSchema.
func validChunk(v *jsjson.Object) bool {
	switch v.GetString("type") {
	case "ping", "message_stop":
		return true
	case "content_block_start":
		_, ok := getNum(v, "index")
		cb := getObj(v, "content_block")
		return ok && cb != nil && knownBlockTypes[cb.GetString("type")]
	case "content_block_stop":
		_, ok := getNum(v, "index")
		return ok
	case "content_block_delta":
		_, ok := getNum(v, "index")
		d := getObj(v, "delta")
		return ok && d != nil && knownDeltaTypes[d.GetString("type")]
	case "message_start":
		m := getObj(v, "message")
		if m == nil || getObj(m, "usage") == nil {
			return false
		}
		_, ok := getNum(getObj(m, "usage"), "input_tokens")
		return ok
	case "message_delta":
		u := getObj(v, "usage")
		if getObj(v, "delta") == nil || u == nil {
			return false
		}
		_, ok := getNum(u, "output_tokens")
		return ok
	case "error":
		e := getObj(v, "error")
		if e == nil {
			return false
		}
		_, ok1 := getv(e, "type").(string)
		_, ok2 := getv(e, "message").(string)
		return ok1 && ok2
	}
	return false
}

func (s *streamState) handle(ev providerutils.JSONEvent[any], emit func(provider.StreamPart)) {
	if s.includeRaw {
		emit(provider.StreamPart{Type: provider.StreamRaw, RawValue: ev.RawValue})
	}
	if ev.Err != nil {
		var tv *provider.TypeValidationError
		if !errors.As(ev.Err, &tv) {
			emit(provider.StreamPart{Type: provider.StreamError, Error: ev.Err})
			return
		}
	}
	v, ok := ev.RawValue.(*jsjson.Object)
	if !ok || !validChunk(v) {
		emit(typeErr(ev.RawValue, "invalid chunk"))
		return
	}
	a := s.a
	switch v.GetString("type") {
	case "ping":
	case "content_block_start":
		index, _ := getNum(v, "index")
		id := idx(index)
		part := getObj(v, "content_block")
		ct := part.GetString("type")
		if ct == "fallback" {
			return
		}
		s.blockType = ct
		switch ct {
		case "text":
			if a.usesJSONTool {
				return
			}
			s.blocks[index] = &streamBlock{typ: "text"}
			emit(provider.StreamPart{Type: provider.StreamTextStart, ID: id})
		case "thinking":
			s.blocks[index] = &streamBlock{typ: "reasoning"}
			emit(provider.StreamPart{Type: provider.StreamReasoningStart, ID: id})
		case "redacted_thinking":
			s.blocks[index] = &streamBlock{typ: "reasoning"}
			emit(provider.StreamPart{Type: provider.StreamReasoningStart, ID: id,
				ProviderMetadata: provider.ProviderMetadata{"anthropic": jsjson.Obj("redactedData", getv(part, "data"))}})
		case "compaction":
			s.blocks[index] = &streamBlock{typ: "text"}
			emit(provider.StreamPart{Type: provider.StreamTextStart, ID: id,
				ProviderMetadata: provider.ProviderMetadata{"anthropic": jsjson.Obj("type", "compaction")}})
		case "tool_use":
			if a.usesJSONTool && part.GetString("name") == "json" {
				s.isJSONFromTool = true
				s.blocks[index] = &streamBlock{typ: "text"}
				emit(provider.StreamPart{Type: provider.StreamTextStart, ID: id})
				return
			}
			initial := ""
			if in, ok := getv(part, "input").(*jsjson.Object); ok && in != nil && in.Len() > 0 {
				initial = jsjson.MarshalString(in)
			}
			s.blocks[index] = &streamBlock{typ: "tool-call", toolCallID: part.GetString("id"), toolName: part.GetString("name"),
				input: initial, firstDelta: initial == "", caller: callerInfo(getv(part, "caller"))}
			emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: part.GetString("id"), ToolName: part.GetString("name")})
		}
	case "content_block_stop":
		index, _ := getNum(v, "index")
		if b := s.blocks[index]; b != nil {
			switch b.typ {
			case "text":
				emit(provider.StreamPart{Type: provider.StreamTextEnd, ID: idx(index)})
			case "reasoning":
				emit(provider.StreamPart{Type: provider.StreamReasoningEnd, ID: idx(index)})
			case "tool-call":
				if !(a.usesJSONTool && b.toolName == "json") {
					emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: b.toolCallID})
					input := b.input
					if input == "" {
						input = "{}"
					}
					p := provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: b.toolCallID, ToolName: b.toolName, Input: input}
					if b.caller != nil {
						p.ProviderMetadata = provider.ProviderMetadata{"anthropic": jsjson.Obj("caller", b.caller)}
					}
					emit(p)
				}
			}
			delete(s.blocks, index)
		}
		s.blockType = ""
	case "content_block_delta":
		index, _ := getNum(v, "index")
		id := idx(index)
		d := getObj(v, "delta")
		switch d.GetString("type") {
		case "text_delta":
			if a.usesJSONTool {
				return
			}
			emit(provider.StreamPart{Type: provider.StreamTextDelta, ID: id, Delta: d.GetString("text")})
		case "thinking_delta":
			emit(provider.StreamPart{Type: provider.StreamReasoningDelta, ID: id, Delta: d.GetString("thinking")})
		case "signature_delta":
			if s.blockType == "thinking" {
				emit(provider.StreamPart{Type: provider.StreamReasoningDelta, ID: id, Delta: "",
					ProviderMetadata: provider.ProviderMetadata{"anthropic": jsjson.Obj("signature", getv(d, "signature"))}})
			}
		case "compaction_delta":
			if c, ok := getv(d, "content").(string); ok {
				emit(provider.StreamPart{Type: provider.StreamTextDelta, ID: id, Delta: c})
			}
		case "input_json_delta":
			b := s.blocks[index]
			delta := d.GetString("partial_json")
			if delta == "" {
				return
			}
			if s.isJSONFromTool {
				if b == nil || b.typ != "text" {
					return
				}
				emit(provider.StreamPart{Type: provider.StreamTextDelta, ID: id, Delta: delta})
				return
			}
			if b == nil || b.typ != "tool-call" {
				return
			}
			emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: b.toolCallID, Delta: delta})
			b.input += delta
			b.firstDelta = false
		}
	case "message_start":
		m := getObj(v, "message")
		u := getObj(m, "usage")
		s.usage.Set("input_tokens", getv(u, "input_tokens"))
		s.usage.Set("cache_read_input_tokens", numOr0(getv(u, "cache_read_input_tokens")))
		s.usage.Set("cache_creation_input_tokens", numOr0(getv(u, "cache_creation_input_tokens")))
		s.rawUsage = u.Clone()
		if c := getObj(m, "container"); c != nil {
			s.container = jsjson.Obj("expiresAt", getv(c, "expires_at"), "id", getv(c, "id"), "skills", nil)
		}
		if sr := getv(m, "stop_reason"); sr != nil && !jsjson.IsUndefined(sr) {
			s.finish = finishReason(sr, s.isJSONFromTool)
		}
		emit(provider.StreamPart{Type: provider.StreamResponseMetadata, ID: optString(getv(m, "id")), ModelID: optString(getv(m, "model"))})
		if content, ok := getv(m, "content").([]any); ok {
			for _, c := range content {
				p := asObj(c)
				if p.GetString("type") != "tool_use" {
					continue
				}
				in := getv(p, "input")
				if in == nil || jsjson.IsUndefined(in) {
					in = jsjson.NewObject()
				}
				inputStr := jsjson.MarshalString(in)
				pid, name := p.GetString("id"), p.GetString("name")
				emit(provider.StreamPart{Type: provider.StreamToolInputStart, ID: pid, ToolName: name})
				emit(provider.StreamPart{Type: provider.StreamToolInputDelta, ID: pid, Delta: inputStr})
				emit(provider.StreamPart{Type: provider.StreamToolInputEnd, ID: pid})
				tc := provider.StreamPart{Type: provider.StreamToolCall, ToolCallID: pid, ToolName: name, Input: inputStr}
				if ci := callerInfo(getv(p, "caller")); ci != nil {
					tc.ProviderMetadata = provider.ProviderMetadata{"anthropic": jsjson.Obj("caller", ci)}
				}
				emit(tc)
			}
		}
	case "message_delta":
		u := stripUsage(getObj(v, "usage"))
		d := getObj(v, "delta")
		if x, ok := getNum(u, "input_tokens"); ok {
			s.usage.Set("input_tokens", x)
		}
		s.usage.Set("output_tokens", getv(u, "output_tokens"))
		if x, ok := getNum(u, "cache_read_input_tokens"); ok {
			s.usage.Set("cache_read_input_tokens", x)
		}
		if x, ok := getNum(u, "cache_creation_input_tokens"); ok {
			s.usage.Set("cache_creation_input_tokens", x)
		}
		if it, ok := getv(u, "iterations").([]any); ok {
			s.usage.Set("iterations", it)
		}
		s.finish = finishReason(getv(d, "stop_reason"), s.isJSONFromTool)
		s.stopSequence = nullish(getv(d, "stop_sequence"))
		s.stopDetails = mapStopDetails(getv(d, "stop_details"))
		s.container = mapContainer(getv(d, "container"), true)
		if cm := getv(v, "context_management"); jsTruthy(cm) {
			s.contextMgmt = mapContextManagement(cm)
		}
		merged := jsjson.NewObject()
		if s.rawUsage != nil {
			merged = s.rawUsage.Clone()
		}
		for _, k := range u.Keys() {
			x, _ := u.Get(k)
			merged.Set(k, x)
		}
		s.rawUsage = merged
	case "message_stop":
		var rawUsage any
		if s.rawUsage != nil {
			rawUsage = s.rawUsage
		}
		meta := jsjson.Obj("usage", rawUsage, "stopSequence", s.stopSequence, "stopDetails", s.stopDetails,
			"iterations", mapIterations(getv(s.usage, "iterations")), "container", s.container,
			"contextManagement", s.contextMgmt)
		var raw any
		if s.rawUsage != nil {
			raw = s.rawUsage
		}
		usage := convertUsage(s.usage, raw)
		fr := s.finish
		emit(provider.StreamPart{Type: provider.StreamFinish, FinishReason: &fr, Usage: &usage, ProviderMetadata: a.metadata(meta)})
	case "error":
		e := getObj(v, "error")
		emit(provider.StreamPart{Type: provider.StreamError, Error: jsjson.Obj("type", getv(e, "type"), "message", getv(e, "message"))})
	}
}

func numOr0(v any) any {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0.0
}

// DoStream is doStream.
func (m *Model) DoStream(ctx context.Context, opts provider.CallOptions) (*provider.StreamResult, error) {
	a, headers, err := m.prepare(opts, true)
	if err != nil {
		return nil, err
	}
	url := m.url()
	resp, respHeaders, err := providerutils.PostJSON(ctx, providerutils.PostJSONOptions{
		URL: url, Headers: headers, Body: a.body, Fetch: m.cfg.Fetch, OnError: errorHandler(),
	})
	if err != nil {
		return nil, err
	}
	st := newStreamState(a, opts.IncludeRawChunks)
	next, stop := iter.Pull(providerutils.ParseJSONEventStream[any](resp.Body))
	queue := []provider.StreamPart{{Type: provider.StreamStreamStart, Warnings: a.warnings}}
	done := false
	emit := func(p provider.StreamPart) { queue = append(queue, p) }
	// fill pulls chunks until the queue holds at least n parts or the
	// stream ends.
	fill := func(n int) {
		for len(queue) < n && !done {
			ev, ok := next()
			if !ok {
				done = true
				return
			}
			st.handle(ev, emit)
		}
	}
	closeAll := func() {
		stop()
		resp.Body.Close()
	}
	fill(2)
	first := 1
	if len(queue) > 1 && queue[1].Type == provider.StreamRaw {
		fill(3)
		first = 2
	}
	if len(queue) > first && queue[first].Type == provider.StreamError {
		closeAll()
		e := queue[first].Error
		msg, typ := "", ""
		var bodyStr string
		if o, ok := e.(*jsjson.Object); ok {
			msg, typ = o.GetString("message"), o.GetString("type")
			bodyStr = jsjson.MarshalString(o)
		} else if ge, ok := e.(error); ok {
			msg = ge.Error()
			bodyStr = "{}"
		}
		status := 500
		if typ == "overloaded_error" {
			status = 529
		}
		return nil, provider.NewAPICallError(provider.APICallError{
			Message: msg, URL: url, RequestBodyValues: a.body, StatusCode: status,
			ResponseHeaders: respHeaders, ResponseBody: bodyStr,
		}, provider.Bool(typ == "overloaded_error"))
	}
	stream := func(yield func(provider.StreamPart) bool) {
		defer closeAll()
		for {
			for len(queue) > 0 {
				p := queue[0]
				queue = queue[1:]
				if !yield(p) {
					return
				}
			}
			if done {
				return
			}
			fill(1)
		}
	}
	return &provider.StreamResult{
		Stream:   stream,
		Request:  &provider.RequestInfo{Body: a.body},
		Response: &provider.ResponseInfo{Headers: respHeaders},
	}, nil
}
