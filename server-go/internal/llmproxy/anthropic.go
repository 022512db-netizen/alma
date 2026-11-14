package llmproxy

// anthropic.go: anthropic-api.ts's runAnthropicStream /
// runAnthropicNonStream (over Chat Completions) and their Responses API
// fallbacks, runAnthropicStreamViaResponses /
// runAnthropicNonStreamViaResponses.

import (
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

func messageStart(id string, model any) *jsonx.Object {
	return obj("type", "message_start", "message", obj(
		"id", id, "type", "message", "role", "assistant", "content", []any{}, "model", model,
		"stop_reason", nil, "stop_sequence", nil, "usage", obj("input_tokens", 0, "output_tokens", 0)))
}

func stopReason(finish any) any {
	switch finish {
	case "stop", "content_filter":
		return "end_turn"
	case "length":
		return "max_tokens"
	case "tool_calls":
		return "tool_use"
	}
	return nil
}

// anthropicChatStream is runAnthropicStream.
func (c *conv) anthropicChatStream(model any, chat *upstream, emit func(*jsonx.Object)) (err error) {
	defer recoverJS(&err)
	messageID := uniqueID("msg")
	var inputTokens, outputTokens any = 0, 0
	emit(messageStart(messageID, model))

	stream, err := c.createStream(chat)
	if err != nil {
		return err
	}
	defer stream.close()

	index := -1
	var toolCall *jsonx.Object
	hasText := false
	var finish any = nil
	finished := false
	for {
		chunk, ok, err := stream.next()
		if err != nil {
			return err
		}
		if !ok {
			break
		}
		if u := get(chunk, "usage"); truthy(u) {
			inputTokens = get(u, "prompt_tokens")
			outputTokens = get(u, "completion_tokens")
		}
		choice := opt(get(chunk, "choices"), "0")
		if !truthy(choice) {
			continue
		}
		delta := get(choice, "delta")
		finish = get(choice, "finish_reason")
		if truthy(finish) {
			finished = true
		}
		if content := get(delta, "content"); truthy(content) {
			if !hasText {
				hasText = true
				index++
				emit(obj("type", "content_block_start", "index", index, "content_block", obj("type", "text", "text", "")))
			}
			emit(obj("type", "content_block_delta", "index", index, "delta", obj("type", "text_delta", "text", content)))
		}
		if tcs := get(delta, "tool_calls"); truthy(tcs) && toNum(get(tcs, "length")) > 0 {
			for _, tc := range iterate(tcs, "delta.tool_calls") {
				if truthy(opt(get(tc, "function"), "name")) {
					if hasText && toolCall == nil {
						emit(obj("type", "content_block_stop", "index", index))
					}
					if toolCall != nil {
						emit(obj("type", "content_block_stop", "index", index))
					}
					index++
					id := or(get(tc, "id"), undefined)
					if !truthy(id) {
						id = uniqueID("toolu")
					}
					toolCall = obj("id", id, "name", get(get(tc, "function"), "name"))
					emit(obj("type", "content_block_start", "index", index, "content_block", obj(
						"type", "tool_use", "id", toolCall.Val("id"), "name", valOrUndef(toolCall, "name"), "input", jsonx.NewObject())))
				}
				if args := opt(get(tc, "function"), "arguments"); truthy(args) && toolCall != nil {
					emit(obj("type", "content_block_delta", "index", index, "delta", obj("type", "input_json_delta", "partial_json", args)))
				}
			}
		}
	}
	if c.ctx.Err() != nil {
		return newErr(abortedMessage)
	}
	if !finished {
		return newErr(chatTruncatedMessage)
	}
	if index >= 0 {
		emit(obj("type", "content_block_stop", "index", index))
	}
	sr := stopReason(finish)
	if sr == nil {
		sr = undefined
	}
	emit(obj("type", "message_delta",
		"delta", obj("type", "message_delta", "stop_reason", sr, "stop_sequence", nil),
		"usage", obj("input_tokens", inputTokens, "output_tokens", outputTokens)))
	emit(obj("type", "message_stop"))
	return nil
}

func valOrUndef(o *jsonx.Object, k string) any {
	if v, ok := o.Get(k); ok {
		return v
	}
	return undefined
}

// anthropicChatNonStream is runAnthropicNonStream.
func (c *conv) anthropicChatNonStream(model any, chat *upstream) (msg *jsonx.Object, err error) {
	defer recoverJS(&err)
	response, err := c.createJSON(chat)
	if err != nil {
		return nil, err
	}
	choice := opt(get(response, "choices"), "0")
	if !truthy(choice) {
		return nil, newErr("No choices returned from the API")
	}
	content := []any{}
	m := get(choice, "message")
	if text := get(m, "content"); truthy(text) {
		content = append(content, obj("type", "text", "text", text))
	}
	if tcs := get(m, "tool_calls"); truthy(tcs) {
		for _, tc := range iterate(tcs, "choice.message.tool_calls") {
			if !hasIn(tc, "function") {
				continue
			}
			fn := get(tc, "function")
			name := get(fn, "name")
			input, err := c.parseJSONText(toStr(or(get(fn, "arguments"), "{}")))
			if err != nil {
				return nil, err
			}
			content = append(content, obj("type", "tool_use", "id", get(tc, "id"), "name", name, "input", input))
		}
	}
	return obj("id", uniqueID("msg"), "type", "message", "role", "assistant", "content", content, "model", model,
		"stop_reason", stopReason(get(choice, "finish_reason")), "stop_sequence", nil,
		"usage", obj("input_tokens", or(opt(get(response, "usage"), "prompt_tokens"), 0), "output_tokens", or(opt(get(response, "usage"), "completion_tokens"), 0))), nil
}

// isNotChatModelError is anthropic-api.ts's.
func isNotChatModelError(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "not a chat model") || strings.Contains(m, "not supported in the v1/chat/completions") ||
		strings.Contains(m, "use v1/completions") || strings.Contains(m, "use v1/responses")
}

// netFetch is networkFetch: its rejection's message.
func (c *conv) netFetch(req providers.StreamRequest) (*providers.StreamResponse, error) {
	res, err := c.svc.Fetch.Net(c.ctx, req)
	if err == nil {
		return res, nil
	}
	if msg, ok := providers.FetchFailure(err); ok {
		return nil, newErr(msg)
	}
	if c.ctx.Err() != nil {
		return nil, newErr("This operation was aborted")
	}
	return nil, newErr(err.Error())
}

// responsesError is the `Responses API error: ${status} ${text}` a non-ok
// response becomes.
func (c *conv) responsesError(res *providers.StreamResponse) error {
	defer res.Body.Close()
	text, err := c.readText(res)
	if err != nil {
		return err
	}
	return newErr("Responses API error: " + strconv.Itoa(res.Status) + " " + text)
}

// anthropicResponsesStream is runAnthropicStreamViaResponses.
func (c *conv) anthropicResponsesStream(model any, req providers.StreamRequest, emit func(*jsonx.Object)) (err error) {
	defer recoverJS(&err)
	messageID := uniqueID("msg")
	var inputTokens, outputTokens any = 0, 0
	res, err := c.netFetch(req)
	if err != nil {
		return err
	}
	if !res.OK() {
		return c.responsesError(res)
	}
	defer res.Body.Close()
	emit(messageStart(messageID, model))

	cr := newChunkReader(res.Body)
	defer cr.stop()
	var dec textStream
	buffer := ""
	index := -1
	hasText := false
	var toolCall *jsonx.Object
	terminal := false

read:
	for {
		if c.ctx.Err() != nil {
			return newErr(abortedMessage)
		}
		var rr readResult
		timer := time.NewTimer(chunkTimeout)
		select {
		case rr = <-cr.ch:
		case <-c.ctx.Done():
			timer.Stop()
			break read
		case <-timer.C:
			return stalledError(chunkTimeout)
		}
		timer.Stop()
		if rr.err != nil {
			if rr.err == io.EOF || c.ctx.Err() != nil {
				break
			}
			return newErr(c.readError(rr.err))
		}
		buffer += dec.decode(rr.b, true)
		lines := strings.Split(buffer, "\n")
		buffer = lines[len(lines)-1]
		for _, line := range lines[:len(lines)-1] {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			data := jsonx.TrimJS(line[len("data: "):])
			if data == "[DONE]" {
				continue
			}
			event, perr := jsonx.Parse([]byte(data))
			if perr != nil || !jsonx.IsJSObject(event) {
				continue
			}
			typ := get(event, "type")
			if strictEq(typ, "response.failed") {
				return newErr(toStr(or(opt(opt(get(event, "response"), "error"), "message"), "Response failed")))
			}
			if strictEq(typ, "error") {
				return newErr(toStr(or(or(get(event, "message"), opt(get(event, "error"), "message")), "Response stream error")))
			}
			if strictEq(typ, "response.completed") || strictEq(typ, "response.incomplete") {
				terminal = true
			}
			switch {
			case strictEq(typ, "response.output_text.delta") && truthy(get(event, "delta")):
				if !hasText {
					hasText = true
					index++
					emit(obj("type", "content_block_start", "index", index, "content_block", obj("type", "text", "text", "")))
				}
				emit(obj("type", "content_block_delta", "index", index, "delta", obj("type", "text_delta", "text", get(event, "delta"))))
			case strictEq(typ, "response.function_call_arguments.delta") && truthy(get(event, "delta")):
				if toolCall != nil {
					emit(obj("type", "content_block_delta", "index", index, "delta", obj("type", "input_json_delta", "partial_json", get(event, "delta"))))
				}
			case strictEq(typ, "response.output_item.added") && strictEq(opt(get(event, "item"), "type"), "function_call"):
				if hasText {
					emit(obj("type", "content_block_stop", "index", index))
					hasText = false
				}
				index++
				item := get(event, "item")
				id := get(item, "call_id")
				if !truthy(id) {
					id = uniqueID("toolu")
				}
				toolCall = obj("id", id, "name", get(item, "name"))
				emit(obj("type", "content_block_start", "index", index, "content_block", obj(
					"type", "tool_use", "id", id, "name", valOrUndef(toolCall, "name"), "input", jsonx.NewObject())))
			case strictEq(typ, "response.output_item.done") && toolCall != nil:
				emit(obj("type", "content_block_stop", "index", index))
				toolCall = nil
			case strictEq(typ, "response.completed") && truthy(get(event, "response")):
				r := get(event, "response")
				inputTokens = or(opt(get(r, "usage"), "input_tokens"), 0)
				outputTokens = or(opt(get(r, "usage"), "output_tokens"), 0)
			}
		}
	}
	if c.ctx.Err() != nil {
		return newErr(abortedMessage)
	}
	if !terminal {
		return newErr(responsesTruncatedMessage)
	}
	if hasText || toolCall != nil {
		emit(obj("type", "content_block_stop", "index", index))
	}
	emit(obj("type", "message_delta",
		"delta", obj("type", "message_delta", "stop_reason", "end_turn", "stop_sequence", nil),
		"usage", obj("input_tokens", inputTokens, "output_tokens", outputTokens)))
	emit(obj("type", "message_stop"))
	return nil
}

// anthropicResponsesNonStream is runAnthropicNonStreamViaResponses.
func (c *conv) anthropicResponsesNonStream(model any, req providers.StreamRequest) (msg *jsonx.Object, err error) {
	defer recoverJS(&err)
	res, err := c.netFetch(req)
	if err != nil {
		return nil, err
	}
	if !res.OK() {
		return nil, c.responsesError(res)
	}
	text, err := c.readBodyText(res)
	if err != nil {
		return nil, err
	}
	result, err := c.parseJSONText(text)
	if err != nil {
		return nil, err
	}
	content := []any{}
	for _, item := range iterate(or(get(result, "output"), []any{}), "result.output") {
		typ := get(item, "type")
		if strictEq(typ, "message") && truthy(get(item, "content")) {
			for _, part := range iterate(get(item, "content"), "item.content") {
				if strictEq(get(part, "type"), "output_text") {
					content = append(content, obj("type", "text", "text", get(part, "text")))
				}
			}
		} else if strictEq(typ, "function_call") {
			id := get(item, "call_id")
			if !truthy(id) {
				id = uniqueID("toolu")
			}
			name := get(item, "name")
			input, err := c.parseJSONText(toStr(or(get(item, "arguments"), "{}")))
			if err != nil {
				return nil, err
			}
			content = append(content, obj("type", "tool_use", "id", id, "name", name, "input", input))
		}
	}
	var sr any = nil
	if strictEq(get(result, "status"), "completed") {
		sr = "end_turn"
	}
	return obj("id", uniqueID("msg"), "type", "message", "role", "assistant", "content", content, "model", model,
		"stop_reason", sr, "stop_sequence", nil,
		"usage", obj("input_tokens", or(opt(get(result, "usage"), "input_tokens"), 0), "output_tokens", or(opt(get(result, "usage"), "output_tokens"), 0))), nil
}

// readBodyText is anthropic-api.ts's: response.text(), given up when the
// client goes away.
func (c *conv) readBodyText(res *providers.StreamResponse) (string, error) {
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if c.ctx.Err() != nil {
		return "", newErr(abortedMessage)
	}
	if err != nil {
		if errors.Is(err, providers.ErrTerminated) {
			return "", newErr("terminated")
		}
		return "", newErr(c.readError(err))
	}
	var dec textStream
	return dec.decode(b, false), nil
}
