package mockllm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// gen writes one generation reply in a provider's wire format.
type gen struct {
	s     *Server
	w     http.ResponseWriter
	r     *http.Request
	req   *Request
	reply Reply
}

const created = 1700000000

func (g *gen) chunks(text string) []string {
	if text == "" {
		return nil
	}
	if n := g.reply.ChunkSize; n > 0 {
		var out []string
		for text != "" {
			i, k := 0, 0
			for i < len(text) && k < n {
				_, sz := utf8.DecodeRuneInString(text[i:])
				i += sz
				k++
			}
			out = append(out, text[:i])
			text = text[i:]
		}
		return out
	}
	return strings.SplitAfter(text, " ")
}

func (g *gen) usage() Usage {
	if g.reply.Usage != nil {
		return *g.reply.Usage
	}
	in := approxTokens(string(g.req.Body))
	out := approxTokens(g.reply.Text) + approxTokens(g.reply.Reasoning)
	for _, tc := range g.reply.ToolCalls {
		out += approxTokens(tc.Args) + 1
	}
	return Usage{Input: in, Output: out, Reasoning: approxTokens(g.reply.Reasoning)}
}

func (g *gen) toolCalls(prefix string) []ToolCall {
	out := make([]ToolCall, len(g.reply.ToolCalls))
	for i, tc := range g.reply.ToolCalls {
		if tc.ID == "" {
			tc.ID = fmt.Sprintf("%s%d", prefix, g.s.nextID())
		}
		if strings.TrimSpace(tc.Args) == "" {
			tc.Args = "{}"
		}
		out[i] = tc
	}
	return out
}

func (g *gen) json(v any) {
	g.w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(g.w).Encode(v)
}

// sse starts an event stream.
func (g *gen) sse() {
	g.w.Header().Set("Content-Type", "text/event-stream")
	g.w.Header().Set("Cache-Control", "no-cache")
	g.w.WriteHeader(http.StatusOK)
	g.flush()
}

func (g *gen) flush() {
	if f, ok := g.w.(http.Flusher); ok {
		f.Flush()
	}
}

// data writes `data: <json>` (with an `event:` line when event != "").
// It returns false once the client is gone.
func (g *gen) data(event string, v any) bool {
	if g.reply.Delay > 0 {
		select {
		case <-time.After(g.reply.Delay):
		case <-g.r.Context().Done():
			g.s.noteAbort()
			return false
		}
	}
	b, _ := json.Marshal(v)
	if event != "" {
		fmt.Fprintf(g.w, "event: %s\n", event)
	}
	_, err := fmt.Fprintf(g.w, "data: %s\n\n", b)
	g.flush()
	return err == nil && g.r.Context().Err() == nil
}

// hold blocks until the client disconnects (Reply.Hold); it reports
// whether the stream should go on (never, when held).
func (g *gen) hold() bool {
	if !g.reply.Hold {
		return true
	}
	<-g.r.Context().Done()
	g.s.noteAbort()
	return false
}

// malformed ends a stream (or body) with something the SDK cannot parse.
func (g *gen) malformed(stream bool) {
	if stream {
		io.WriteString(g.w, "data: {\"this is\": not json\n\n")
		g.flush()
		return
	}
	g.w.Header().Set("Content-Type", "application/json")
	io.WriteString(g.w, "<html>definitely not json")
}

// ---- OpenAI chat/completions -------------------------------------------

func (g *gen) chat() {
	id := fmt.Sprintf("chatcmpl-mock-%d", g.s.nextID())
	model := g.req.Model
	calls := g.toolCalls("call_")
	u := g.usage()
	finish := g.reply.FinishReason
	if finish == "" {
		finish = "stop"
		if len(calls) > 0 {
			finish = "tool_calls"
		}
	}
	usage := map[string]any{
		"prompt_tokens": u.Input, "completion_tokens": u.Output, "total_tokens": u.Input + u.Output,
		"prompt_tokens_details":     map[string]any{"cached_tokens": u.CachedInput},
		"completion_tokens_details": map[string]any{"reasoning_tokens": u.Reasoning},
	}
	if !g.req.Stream {
		if g.reply.Malformed {
			g.malformed(false)
			return
		}
		msg := map[string]any{"role": "assistant", "content": g.reply.Text}
		if g.reply.Reasoning != "" {
			msg["reasoning_content"] = g.reply.Reasoning
		}
		if len(calls) > 0 {
			var tcs []any
			for _, tc := range calls {
				tcs = append(tcs, map[string]any{"id": tc.ID, "type": "function", "function": map[string]any{"name": tc.Name, "arguments": tc.Args}})
			}
			msg["tool_calls"] = tcs
			if g.reply.Text == "" {
				msg["content"] = nil
			}
		}
		g.json(map[string]any{
			"id": id, "object": "chat.completion", "created": created, "model": model,
			"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}},
			"usage":   usage,
		})
		return
	}
	g.sse()
	chunk := func(delta map[string]any, fin any) bool {
		return g.data("", map[string]any{
			"id": id, "object": "chat.completion.chunk", "created": created, "model": model,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": fin}},
		})
	}
	if !chunk(map[string]any{"role": "assistant", "content": ""}, nil) {
		return
	}
	for _, c := range g.chunks(g.reply.Reasoning) {
		if !chunk(map[string]any{"reasoning_content": c}, nil) {
			return
		}
	}
	for _, c := range g.chunks(g.reply.Text) {
		if !chunk(map[string]any{"content": c}, nil) {
			return
		}
	}
	if g.reply.Malformed {
		g.malformed(true)
		return
	}
	if g.endEarly() {
		return
	}
	for i, tc := range calls {
		if !chunk(map[string]any{"tool_calls": []any{map[string]any{
			"index": i, "id": tc.ID, "type": "function", "function": map[string]any{"name": tc.Name, "arguments": ""},
		}}}, nil) {
			return
		}
		for _, a := range splitHalf(tc.Args) {
			if !chunk(map[string]any{"tool_calls": []any{map[string]any{"index": i, "function": map[string]any{"arguments": a}}}}, nil) {
				return
			}
		}
	}
	if !g.hold() {
		return
	}
	if !chunk(map[string]any{}, finish) {
		return
	}
	if g.data("", map[string]any{"id": id, "object": "chat.completion.chunk", "created": created, "model": model, "choices": []any{}, "usage": usage}) {
		io.WriteString(g.w, "data: [DONE]\n\n")
		g.flush()
	}
}

// endEarly ends a chat stream after its content the way Reply.StreamError,
// Truncate or Cut ask; it reports whether it did.
func (g *gen) endEarly() bool {
	switch {
	case g.reply.StreamError != "":
		g.data("", map[string]any{"error": map[string]any{"message": g.reply.StreamError, "type": g.reply.streamErrorType(), "code": "mock_stream_error"}})
		return true
	case g.reply.Truncate:
		return true
	case g.reply.Cut:
		g.flush()
		panic(http.ErrAbortHandler)
	}
	return false
}

// splitHalf streams a JSON argument string in two pieces, so clients must
// concatenate deltas.
func splitHalf(s string) []string {
	if len(s) < 2 {
		return []string{s}
	}
	return []string{s[:len(s)/2], s[len(s)/2:]}
}

// ---- OpenAI responses --------------------------------------------------

func (g *gen) responses() {
	n := g.s.nextID()
	respID := fmt.Sprintf("resp_mock_%d", n)
	model := g.req.Model
	calls := g.toolCalls("call_")
	u := g.usage()
	usage := map[string]any{
		"input_tokens": u.Input, "output_tokens": u.Output, "total_tokens": u.Input + u.Output,
		"input_tokens_details":  map[string]any{"cached_tokens": u.CachedInput},
		"output_tokens_details": map[string]any{"reasoning_tokens": u.Reasoning},
	}
	var incomplete any
	if g.reply.FinishReason == "length" || g.reply.FinishReason == "max_output_tokens" {
		incomplete = map[string]any{"reason": "max_output_tokens"}
	}
	reasoningItem := map[string]any{
		"type": "reasoning", "id": fmt.Sprintf("rs_mock_%d", n), "encrypted_content": nil,
		"summary": []any{map[string]any{"type": "summary_text", "text": g.reply.Reasoning}},
	}
	if g.reply.ReasoningText {
		reasoningItem["summary"] = []any{}
		reasoningItem["content"] = []any{map[string]any{"type": "reasoning_text", "text": g.reply.Reasoning}}
	}
	msgID := fmt.Sprintf("msg_mock_%d", n)
	msgItem := func(text string, status string) map[string]any {
		content := []any{}
		if status == "completed" {
			content = append(content, map[string]any{"type": "output_text", "text": text, "annotations": []any{}, "logprobs": []any{}})
		}
		return map[string]any{"type": "message", "id": msgID, "role": "assistant", "status": status, "content": content}
	}
	fcItem := func(i int, tc ToolCall, args, status string) map[string]any {
		return map[string]any{
			"type": "function_call", "id": fmt.Sprintf("fc_mock_%d_%d", n, i), "call_id": tc.ID,
			"name": tc.Name, "arguments": args, "status": status,
		}
	}
	response := func(status string, output []any, withUsage bool) map[string]any {
		r := map[string]any{
			"id": respID, "object": "response", "created_at": created, "model": model, "status": status,
			"output": output, "incomplete_details": incomplete, "error": nil,
		}
		if withUsage {
			r["usage"] = usage
		} else {
			r["usage"] = nil
		}
		return r
	}
	var final []any
	if g.reply.Reasoning != "" {
		final = append(final, reasoningItem)
	}
	if g.reply.Text != "" || len(calls) == 0 {
		final = append(final, msgItem(g.reply.Text, "completed"))
	}
	for i, tc := range calls {
		final = append(final, fcItem(i, tc, tc.Args, "completed"))
	}
	if !g.req.Stream {
		if g.reply.Malformed {
			g.malformed(false)
			return
		}
		status := "completed"
		if incomplete != nil {
			status = "incomplete"
		}
		g.json(response(status, final, true))
		return
	}
	g.sse()
	seq := 0
	ev := func(typ string, fields map[string]any) bool {
		fields["type"] = typ
		fields["sequence_number"] = seq
		seq++
		return g.data(typ, fields)
	}
	if !ev("response.created", map[string]any{"response": response("in_progress", []any{}, false)}) {
		return
	}
	idx := 0
	if g.reply.Reasoning != "" {
		item := map[string]any{"type": "reasoning", "id": reasoningItem["id"], "summary": []any{}, "encrypted_content": nil}
		if !ev("response.output_item.added", map[string]any{"output_index": idx, "item": item}) {
			return
		}
		if g.reply.ReasoningText {
			item["content"] = []any{}
			ev("response.content_part.added", map[string]any{"item_id": reasoningItem["id"], "output_index": idx, "content_index": 0, "part": map[string]any{"type": "reasoning_text", "text": ""}})
			for _, c := range g.chunks(g.reply.Reasoning) {
				if !ev("response.reasoning_text.delta", map[string]any{"item_id": reasoningItem["id"], "output_index": idx, "content_index": 0, "delta": c}) {
					return
				}
			}
			ev("response.reasoning_text.done", map[string]any{"item_id": reasoningItem["id"], "output_index": idx, "content_index": 0, "text": g.reply.Reasoning})
		} else {
			ev("response.reasoning_summary_part.added", map[string]any{"item_id": reasoningItem["id"], "output_index": idx, "summary_index": 0, "part": map[string]any{"type": "summary_text", "text": ""}})
			for _, c := range g.chunks(g.reply.Reasoning) {
				if !ev("response.reasoning_summary_text.delta", map[string]any{"item_id": reasoningItem["id"], "output_index": idx, "summary_index": 0, "delta": c}) {
					return
				}
			}
			ev("response.reasoning_summary_text.done", map[string]any{"item_id": reasoningItem["id"], "output_index": idx, "summary_index": 0, "text": g.reply.Reasoning})
			ev("response.reasoning_summary_part.done", map[string]any{"item_id": reasoningItem["id"], "output_index": idx, "summary_index": 0, "part": map[string]any{"type": "summary_text", "text": g.reply.Reasoning}})
		}
		if !ev("response.output_item.done", map[string]any{"output_index": idx, "item": reasoningItem}) {
			return
		}
		idx++
	}
	if g.reply.Text != "" || len(calls) == 0 {
		if !ev("response.output_item.added", map[string]any{"output_index": idx, "item": msgItem("", "in_progress")}) {
			return
		}
		ev("response.content_part.added", map[string]any{"item_id": msgID, "output_index": idx, "content_index": 0, "part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}}})
		for _, c := range g.chunks(g.reply.Text) {
			if !ev("response.output_text.delta", map[string]any{"item_id": msgID, "output_index": idx, "content_index": 0, "delta": c, "logprobs": []any{}}) {
				return
			}
		}
		if g.reply.Malformed {
			g.malformed(true)
			return
		}
		ev("response.output_text.done", map[string]any{"item_id": msgID, "output_index": idx, "content_index": 0, "text": g.reply.Text})
		ev("response.content_part.done", map[string]any{"item_id": msgID, "output_index": idx, "content_index": 0, "part": map[string]any{"type": "output_text", "text": g.reply.Text, "annotations": []any{}}})
		if !ev("response.output_item.done", map[string]any{"output_index": idx, "item": msgItem(g.reply.Text, "completed")}) {
			return
		}
		idx++
	} else if g.reply.Malformed {
		g.malformed(true)
		return
	}
	for i, tc := range calls {
		it := fcItem(i, tc, "", "in_progress")
		if !ev("response.output_item.added", map[string]any{"output_index": idx, "item": it}) {
			return
		}
		for _, a := range splitHalf(tc.Args) {
			if !ev("response.function_call_arguments.delta", map[string]any{"item_id": it["id"], "output_index": idx, "delta": a}) {
				return
			}
		}
		ev("response.function_call_arguments.done", map[string]any{"item_id": it["id"], "output_index": idx, "arguments": tc.Args})
		if !ev("response.output_item.done", map[string]any{"output_index": idx, "item": fcItem(i, tc, tc.Args, "completed")}) {
			return
		}
		idx++
	}
	switch {
	case g.reply.StreamError != "":
		r := response("failed", final, false)
		r["error"] = map[string]any{"code": g.reply.streamErrorType(), "message": g.reply.StreamError}
		ev("response.failed", map[string]any{"response": r})
		return
	case g.reply.Truncate:
		return
	case g.reply.Cut:
		g.flush()
		panic(http.ErrAbortHandler)
	}
	if !g.hold() {
		return
	}
	if incomplete != nil {
		ev("response.incomplete", map[string]any{"response": response("incomplete", final, true)})
		return
	}
	ev("response.completed", map[string]any{"response": response("completed", final, true)})
}

// ---- Anthropic messages ------------------------------------------------

func (g *gen) anthropic() {
	n := g.s.nextID()
	id := fmt.Sprintf("msg_mock_%d", n)
	model := g.req.Model
	calls := g.toolCalls("toolu_mock_")
	u := g.usage()
	stop := g.reply.FinishReason
	if stop == "" {
		stop = "end_turn"
		if len(calls) > 0 {
			stop = "tool_use"
		}
	}
	signature := fmt.Sprintf("sig_mock_%d", n)
	if !g.req.Stream {
		if g.reply.Malformed {
			g.malformed(false)
			return
		}
		content := []any{}
		if g.reply.Reasoning != "" {
			content = append(content, map[string]any{"type": "thinking", "thinking": g.reply.Reasoning, "signature": signature})
		}
		if g.reply.Text != "" {
			content = append(content, map[string]any{"type": "text", "text": g.reply.Text})
		}
		for _, tc := range calls {
			var input any = map[string]any{}
			_ = json.Unmarshal([]byte(tc.Args), &input)
			content = append(content, map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": input})
		}
		g.json(map[string]any{
			"id": id, "type": "message", "role": "assistant", "model": model, "content": content,
			"stop_reason": stop, "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": u.Input, "output_tokens": u.Output, "cache_read_input_tokens": u.CachedInput, "cache_creation_input_tokens": 0},
		})
		return
	}
	g.sse()
	ev := func(typ string, fields map[string]any) bool {
		fields["type"] = typ
		return g.data(typ, fields)
	}
	if !ev("message_start", map[string]any{"message": map[string]any{
		"id": id, "type": "message", "role": "assistant", "model": model, "content": []any{},
		"stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": u.Input, "output_tokens": 1, "cache_read_input_tokens": u.CachedInput, "cache_creation_input_tokens": 0},
	}}) {
		return
	}
	idx := 0
	if g.reply.Reasoning != "" {
		ev("content_block_start", map[string]any{"index": idx, "content_block": map[string]any{"type": "thinking", "thinking": "", "signature": ""}})
		for _, c := range g.chunks(g.reply.Reasoning) {
			if !ev("content_block_delta", map[string]any{"index": idx, "delta": map[string]any{"type": "thinking_delta", "thinking": c}}) {
				return
			}
		}
		ev("content_block_delta", map[string]any{"index": idx, "delta": map[string]any{"type": "signature_delta", "signature": signature}})
		ev("content_block_stop", map[string]any{"index": idx})
		idx++
	}
	if g.reply.Text != "" {
		ev("content_block_start", map[string]any{"index": idx, "content_block": map[string]any{"type": "text", "text": ""}})
		for _, c := range g.chunks(g.reply.Text) {
			if !ev("content_block_delta", map[string]any{"index": idx, "delta": map[string]any{"type": "text_delta", "text": c}}) {
				return
			}
		}
		ev("content_block_stop", map[string]any{"index": idx})
		idx++
	}
	if g.reply.Malformed {
		g.malformed(true)
		return
	}
	for _, tc := range calls {
		ev("content_block_start", map[string]any{"index": idx, "content_block": map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": map[string]any{}}})
		for _, a := range splitHalf(tc.Args) {
			if !ev("content_block_delta", map[string]any{"index": idx, "delta": map[string]any{"type": "input_json_delta", "partial_json": a}}) {
				return
			}
		}
		ev("content_block_stop", map[string]any{"index": idx})
		idx++
	}
	if !g.hold() {
		return
	}
	ev("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": u.Output}})
	ev("message_stop", map[string]any{})
}

// ---- Google generateContent --------------------------------------------

func (g *gen) google() {
	calls := g.toolCalls("")
	u := g.usage()
	finish := g.reply.FinishReason
	if finish == "" {
		finish = "STOP"
	}
	usage := map[string]any{
		"promptTokenCount": u.Input, "candidatesTokenCount": u.Output, "totalTokenCount": u.Input + u.Output,
		"thoughtsTokenCount": u.Reasoning, "cachedContentTokenCount": u.CachedInput,
	}
	fcPart := func(tc ToolCall) map[string]any {
		var args any = map[string]any{}
		_ = json.Unmarshal([]byte(tc.Args), &args)
		return map[string]any{"functionCall": map[string]any{"name": tc.Name, "args": args}}
	}
	resp := func(parts []any, fin string, withUsage bool) map[string]any {
		cand := map[string]any{"content": map[string]any{"role": "model", "parts": parts}, "index": 0}
		if fin != "" {
			cand["finishReason"] = fin
		}
		r := map[string]any{"candidates": []any{cand}, "modelVersion": g.req.Model}
		if withUsage {
			r["usageMetadata"] = usage
		}
		return r
	}
	if !g.req.Stream {
		if g.reply.Malformed {
			g.malformed(false)
			return
		}
		parts := []any{}
		if g.reply.Reasoning != "" {
			parts = append(parts, map[string]any{"text": g.reply.Reasoning, "thought": true})
		}
		if g.reply.Text != "" {
			parts = append(parts, map[string]any{"text": g.reply.Text})
		}
		for _, tc := range calls {
			parts = append(parts, fcPart(tc))
		}
		g.json(resp(parts, finish, true))
		return
	}
	g.sse()
	for _, c := range g.chunks(g.reply.Reasoning) {
		if !g.data("", resp([]any{map[string]any{"text": c, "thought": true}}, "", false)) {
			return
		}
	}
	for _, c := range g.chunks(g.reply.Text) {
		if !g.data("", resp([]any{map[string]any{"text": c}}, "", false)) {
			return
		}
	}
	if g.reply.Malformed {
		g.malformed(true)
		return
	}
	if !g.hold() {
		return
	}
	var parts []any
	for _, tc := range calls {
		parts = append(parts, fcPart(tc))
	}
	if parts == nil {
		parts = []any{map[string]any{"text": ""}}
	}
	g.data("", resp(parts, finish, true))
}
