package llmproxy

// responses.go: responses-api.ts's runCreateResponseStream /
// handleOneTurnStream / closeLastOutputItem, the Responses API served from
// one Chat Completions stream.

import (
	"log"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// responsesRun emits a Responses API request's events. emit sets the
// sequence number (the events end with it, as the TS placeholder does).
type responsesRun struct {
	c    *conv
	ro   *jsonx.Object
	seq  int
	emit func(ev *jsonx.Object)
}

func (r *responsesRun) send(ev *jsonx.Object) {
	ev.Set("sequence_number", r.seq)
	r.seq++
	r.emit(ev)
}

func (r *responsesRun) output() []any {
	out, _ := r.ro.Val("output").([]any)
	return out
}

func (r *responsesRun) push(item *jsonx.Object) {
	r.ro.Set("output", append(r.output(), item))
}

func (r *responsesRun) lastIndex() int { return len(r.output()) - 1 }

// run is runCreateResponseStream.
func (r *responsesRun) run(chat *upstream) {
	r.send(obj("type", "response.created", "response", r.ro))
	r.send(obj("type", "response.in_progress", "response", r.ro))
	if err := r.turnRetryingStalls(chat); err != nil {
		r.ro.Set("status", "failed")
		r.ro.Set("error", obj("code", "server_error", "message", err.Error()))
		r.send(obj("type", "response.failed", "response", r.ro))
		return
	}
	r.ro.Set("status", "completed")
	r.send(obj("type", "response.completed", "response", r.ro))
}

// stallRetries is responses-api.ts's RESPONSES_STALL_RETRIES: attempts after
// the first for an upstream that stalled before the client was sent anything
// past response.in_progress (a fresh request is what Regenerate would do).
const stallRetries = 2

// turnRetryingStalls is innerRunStream's loop around handleOneTurnStream.
func (r *responsesRun) turnRetryingStalls(chat *upstream) error {
	for attempt := 0; ; attempt++ {
		before := r.seq
		err := r.oneTurn(chat)
		if err == nil || r.seq != before || attempt >= stallRetries || r.c.ctx.Err() != nil || !isStalled(err) {
			return err
		}
		log.Printf("[Responses API] Upstream stalled before any output — retrying (%d/%d)", attempt+1, stallRetries)
	}
}

// ev builds an event that ends with the sequence number's placeholder.
func ev(kv ...any) *jsonx.Object {
	o := obj(kv...)
	o.Set("sequence_number", -1)
	return o
}

func (r *responsesRun) oneTurn(chat *upstream) (err error) {
	defer recoverJS(&err)
	stream, err := r.c.createStream(chat)
	if err != nil {
		return err
	}
	defer stream.close()
	usage := r.ro.Val("usage")
	prevIn := orDefault(opt(usage, "input_tokens"), 0.0)
	prevOut := orDefault(opt(usage, "output_tokens"), 0.0)
	prevTotal := orDefault(opt(usage, "total_tokens"), 0.0)
	mode := "text"
	finished := false

	for {
		chunk, ok, err := stream.next()
		if err != nil {
			return err
		}
		if !ok {
			break
		}
		if truthy(opt(opt(get(chunk, "choices"), "0"), "finish_reason")) {
			finished = true
		}
		if u := get(chunk, "usage"); truthy(u) {
			r.ro.Set("usage", obj(
				"input_tokens", jsAdd(prevIn, get(u, "prompt_tokens")),
				"input_tokens_details", obj("cached_tokens", 0),
				"output_tokens", jsAdd(prevOut, get(u, "completion_tokens")),
				"output_tokens_details", obj("reasoning_tokens", 0),
				"total_tokens", jsAdd(prevTotal, get(u, "total_tokens")),
			))
		}
		choice := opt(get(chunk, "choices"), "0")
		if !truthy(choice) {
			continue
		}
		delta := get(choice, "delta")
		content := get(delta, "content")
		reasoning := orDefault(get(delta, "reasoning"), get(delta, "reasoning_content"))

		if truthy(content) || truthy(reasoning) {
			current := last(r.output())
			if truthy(reasoning) {
				if mode == "text" && truthy(current) {
					r.closeLast()
				}
				mode = "reasoning"
			} else {
				if mode == "reasoning" && truthy(current) {
					r.closeLast()
				}
				mode = "text"
			}

			if mode == "text" {
				if !strictEq(opt(current, "type"), "message") || !strictEq(opt(current, "status"), "in_progress") {
					item := obj("id", uniqueID("msg"), "type", "message", "role", "assistant", "status", "in_progress", "content", []any{})
					r.push(item)
					r.send(ev("type", "response.output_item.added", "output_index", r.lastIndex(), "item", item))
				}
			} else {
				if !strictEq(opt(current, "type"), "reasoning") || !strictEq(opt(current, "status"), "in_progress") {
					item := obj("id", uniqueID("rs"), "type", "reasoning", "status", "in_progress", "content", []any{}, "summary", []any{})
					r.push(item)
					r.send(ev("type", "response.output_item.added", "output_index", r.lastIndex(), "item", item))
				}
			}

			msg := last(r.output())
			text := content
			kind, deltaType := "output_text", "response.output_text.delta"
			if mode == "reasoning" {
				text = reasoning
				kind, deltaType = "reasoning_text", "response.reasoning_text.delta"
			}
			parts := get(msg, "content")
			if toNum(get(parts, "length")) == 0 {
				part := obj("type", kind, "text", "")
				if mode == "text" {
					part.Set("annotations", []any{})
				}
				parts = r.appendTo(msg, "content", part)
				r.send(ev("type", "response.content_part.added", "item_id", get(msg, "id"), "output_index", r.lastIndex(),
					"content_index", toNum(get(parts, "length"))-1, "part", part))
			}
			part := lastOf(parts)
			setProp(part, "text", jsAdd(get(part, "text"), text))
			r.send(ev("type", deltaType, "item_id", get(msg, "id"), "output_index", r.lastIndex(),
				"content_index", toNum(get(parts, "length"))-1, "delta", text))
		} else if tcs := get(delta, "tool_calls"); truthy(tcs) && toNum(get(tcs, "length")) > 0 {
			tc := get(tcs, "0")
			if fn := opt(get(tc, "function"), "name"); truthy(fn) {
				var callID any
				if id := get(tc, "id"); truthy(id) {
					callID = slice64(id, "toolCall.id")
				} else {
					callID = uniqueID("call")
				}
				item := obj("type", "function_call", "id", uniqueID("fc"), "call_id", callID, "name", get(get(tc, "function"), "name"), "arguments", "")
				r.push(item)
				r.send(ev("type", "response.output_item.added", "output_index", r.lastIndex(), "item", item))
			}
			if args := opt(get(tc, "function"), "arguments"); truthy(args) {
				cur := last(r.output())
				setProp(cur, "arguments", jsAdd(get(cur, "arguments"), args))
				r.send(ev("type", "response.function_call_arguments.delta", "item_id", get(cur, "id"), "output_index", r.lastIndex(), "delta", args))
			}
		}
	}
	if r.c.ctx.Err() != nil {
		return newErr(abortedMessage)
	}
	if !finished {
		return newErr(chatTruncatedMessage)
	}
	r.closeLast()
	return nil
}

// appendTo is `o[k].push(v)` on an array property; it returns the array.
func (r *responsesRun) appendTo(o any, k string, v any) any {
	oo, ok := o.(*jsonx.Object)
	if !ok {
		throwType("Cannot read properties of %s (reading 'push')", toStr(o))
	}
	arr, ok := oo.Val(k).([]any)
	if !ok {
		throwType("%s.push is not a function", k)
	}
	arr = append(arr, v)
	oo.Set(k, arr)
	return arr
}

func lastOf(v any) any {
	if a, ok := v.([]any); ok {
		return last(a)
	}
	return undefined
}

// setProp is `o.k = v` (a primitive o ignores it).
func setProp(o any, k string, v any) {
	switch x := o.(type) {
	case nil, undefinedT:
		throwType("Cannot set properties of %s (setting '%s')", nullName(o), k)
	case *jsonx.Object:
		setv(x, k, v)
	}
}

func strictEq(v any, s string) bool {
	x, ok := v.(string)
	return ok && x == s
}

// closeLast is closeLastOutputItem.
func (r *responsesRun) closeLast() {
	item, ok := last(r.output()).(*jsonx.Object)
	if !ok {
		return
	}
	idx := r.lastIndex()
	switch item.Val("type") {
	case "message", "reasoning":
		parts, _ := item.Val("content").([]any)
		part := last(parts)
		isText := item.Val("type") == "message"
		show := truthy(part)
		doneType := "response.reasoning_text.done"
		if isText {
			show = strictEq(opt(part, "type"), "output_text")
			doneType = "response.output_text.done"
		}
		if show {
			r.send(ev("type", doneType, "item_id", item.Val("id"), "output_index", idx, "content_index", len(parts)-1, "text", get(part, "text")))
			r.send(ev("type", "response.content_part.done", "item_id", item.Val("id"), "output_index", idx, "content_index", len(parts)-1, "part", part))
		}
		item.Set("status", "completed")
		r.send(ev("type", "response.output_item.done", "output_index", idx, "item", item))
	case "function_call":
		r.send(ev("type", "response.function_call_arguments.done", "item_id", item.Val("id"), "output_index", idx, "arguments", item.Val("arguments")))
		setv(item, "status", "completed")
		r.send(ev("type", "response.output_item.done", "output_index", idx, "item", item))
	}
}
