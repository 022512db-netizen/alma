//go:build contract

package contract

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// generate sends a generate_response for thread tid over ws and returns
// the mark taken before sending.
func generate(t *testing.T, ws *ctWS, tid, model, text string) int {
	t.Helper()
	mark := ws.mark()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}},
	}})
	return mark
}

// turnEvents waits for the end of the turn on thread tid — both a terminal
// event (generation_completed, generation_error or generation_stopped) and
// thread_generating:false, in either order: on an error Node clears
// isGenerating first — and returns that thread's events since mark.
func turnEvents(t *testing.T, ws *ctWS, mark int, tid string) []map[string]any {
	t.Helper()
	ws.waitFor(mark, 60*time.Second, "end of turn (terminal event)", func(m map[string]any) bool {
		return (m["type"] == "generation_completed" || m["type"] == "generation_error" || m["type"] == "generation_stopped") &&
			dig(m, "data", "threadId") == tid
	})
	ws.waitFor(mark, 10*time.Second, "end of turn (thread_generating false)", func(m map[string]any) bool {
		return threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == false
	})
	var out []map[string]any
	for _, m := range ws.since(mark) {
		if dig(m, "data", "id") == tid || dig(m, "data", "threadId") == tid {
			out = append(out, m)
		}
	}
	return out
}

func indexOf(evs []map[string]any, from int, pred func(map[string]any) bool) int {
	for i := from; i < len(evs); i++ {
		if pred(evs[i]) {
			return i
		}
	}
	return -1
}

func evTypes(evs []map[string]any) []string {
	var s []string
	for _, m := range evs {
		s = append(s, str(m["type"]))
	}
	return s
}

func assistantText(msg any) string {
	var b strings.Builder
	parts, _ := dig(msg, "message", "parts").([]any)
	for _, p := range parts {
		if dig(p, "type") == "text" {
			b.WriteString(str(dig(p, "text")))
		}
	}
	return b.String()
}

var messageRowShape = obj{
	"id": "string", "threadId": "string", "parentId": "string|null", "depth": "number",
	"message": obj{"id": "string", "role": "string", "parts": "array"},
	"metadata": "object|null", "createdAt": "string", "updatedAt": "string",
}

func TestChatTurnStreamsAndPersists(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	const reply = "Hello from the contract mock"
	llm.On(mockllm.MatchUserText("ct-stream-turn"), mockllm.Reply{Reasoning: "pondering", Text: reply, ChunkSize: 6, Usage: &mockllm.Usage{Input: 40, Output: 6, Reasoning: 2}})

	// route: WS /ws/threads
	ws := wsDial(t, "/ws/threads")
	mark := generate(t, ws, tid, model, "ct-stream-turn please")
	evs := turnEvents(t, ws, mark, tid)

	userAdded := indexOf(evs, 0, func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "message", "role") == "user"
	})
	genOn := indexOf(evs, 0, func(m map[string]any) bool {
		return m["type"] == "thread_generating" && dig(m, "data", "isGenerating") == true
	})
	asstAdded := indexOf(evs, 0, func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "message", "role") == "assistant"
	})
	completed := indexOf(evs, 0, isType("generation_completed"))
	if userAdded < 0 || genOn < 0 || asstAdded < 0 || completed < 0 || !(userAdded < genOn && genOn < asstAdded && asstAdded < completed) {
		t.Fatalf("turn event order: user=%d generating=%d assistant=%d completed=%d; types %v", userAdded, genOn, asstAdded, completed, evTypes(evs))
	}
	assertShape(t, "user message_added", evs[userAdded], obj{"type": "string", "timestamp": "string", "data": messageRowShape})
	if got := dig(evs[userAdded], "data", "message", "parts", 0, "text"); got != "ct-stream-turn please" {
		t.Fatalf("user message text %v", got)
	}
	asstID := str(dig(evs[asstAdded], "data", "id"))

	// The text arrives as message_delta text_append deltas that add up to the reply.
	var streamed strings.Builder
	sawDone := false
	for _, m := range evs[asstAdded:] {
		if m["type"] != "message_delta" {
			continue
		}
		assertShape(t, "message_delta", m, obj{"data": obj{"threadId": tid, "messageId": asstID, "deltas": arr{obj{"type": "string", "seq": "number", "messageId": asstID}}}})
		for _, d := range m["data"].(map[string]any)["deltas"].([]any) {
			switch dig(d, "type") {
			case "text_append":
				if dig(d, "partType") == "text" {
					streamed.WriteString(str(dig(d, "text")))
				}
			case "text_done":
				if dig(d, "partType") == "text" {
					sawDone = true
				}
			}
		}
	}
	if streamed.String() != reply || !sawDone {
		t.Fatalf("streamed text %q (done=%v), want %q; types %v", streamed.String(), sawDone, reply, evTypes(evs))
	}

	done := evs[completed]
	assertShape(t, "generation_completed", done, obj{"type": "string", "timestamp": "string", "data": obj{
		"threadId": tid, "assistantMessageId": asstID, "turnEndReason": "stop", "toolCallsCount": 0.0,
		"model": "mock-custom", "providerId": "string",
		"usage": obj{"inputTokens": "number", "outputTokens": "number", "totalTokens": "number"},
	}})
	final := indexOf(evs, asstAdded, func(m map[string]any) bool {
		return m["type"] == "message_updated" && dig(m, "data", "id") == asstID && assistantText(m["data"]) == reply
	})
	if final < 0 || final > completed {
		t.Fatalf("no final message_updated with the full reply before generation_completed; types %v", evTypes(evs))
	}

	// The provider saw one streamed chat request carrying the user text.
	gen := llm.RequestsOf(mockllm.KindChat)
	var streamedReq *mockllm.Request
	for i := range gen {
		if gen[i].Stream && strings.Contains(gen[i].LastUserText(), "ct-stream-turn") {
			streamedReq = &gen[i]
		}
	}
	if streamedReq == nil || streamedReq.Model != "mock-custom" {
		t.Fatalf("no streamed chat request for the turn (%d chat requests)", len(gen))
	}

	// Persisted: user + assistant, in order, with the reply text.
	// route: GET /api/threads/:threadId/messages
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 2 {
		t.Fatalf("persisted %d messages, want 2", len(msgs))
	}
	assertShape(t, "persisted user", msgs[0], messageRowShape)
	assertShape(t, "persisted assistant", msgs[1], messageRowShape)
	if dig(msgs[0], "message", "role") != "user" || dig(msgs[1], "message", "role") != "assistant" ||
		dig(msgs[1], "id") != asstID || dig(msgs[1], "parentId") != dig(msgs[0], "id") {
		t.Fatalf("persisted messages: %v", msgs)
	}
	if assistantText(msgs[1]) != reply {
		t.Fatalf("persisted reply %q", assistantText(msgs[1]))
	}
	// route: GET /api/threads/:id
	full := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	if ms, _ := full["messages"].([]any); len(ms) != 2 {
		t.Fatalf("GET thread has %d messages", len(ms))
	}
	if ap, _ := dig(full, "metadata", "activePath").([]any); len(ap) != 2 || ap[1] != asstID {
		t.Fatalf("activePath %v", dig(full, "metadata", "activePath"))
	}

	// route: DELETE /api/messages/:messageId
	mark = ws.mark()
	c.del("/api/messages/" + esc(asstID)).Want(204)
	ws.waitFor(mark, 5*time.Second, "message_deleted", func(m map[string]any) bool {
		return m["type"] == "message_deleted" && dig(m, "data", "id") == asstID && dig(m, "data", "threadId") == tid
	})
	if n := len(c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()); n != 1 {
		t.Fatalf("%d messages after delete, want 1", n)
	}
	c.del("/api/messages/" + esc(asstID)).Want(404)
}

func TestChatTurnToolCallRoundTrip(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	ws := wsDial(t, "/ws/threads")

	// First generation call: ask for a Bash tool call. Once the tool result is
	// in the conversation, answer with text.
	const callID = "call_ct_bash_1"
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(callID) }, mockllm.Reply{Text: "The tool said ct-tool-ok."})
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), "ct-tool-turn") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: callID, Name: "Bash", Args: `{"command":"echo ct-tool-ok","description":"contract test"}`}},
	})
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-tool-turn run it")
	evs := turnEvents(t, ws, mark, tid)

	gens := llm.RequestsOf(mockllm.KindChat)
	var first, second *mockllm.Request
	for i := range gens {
		r := &gens[i]
		if !r.Stream {
			continue
		}
		if r.HasToolResult(callID) {
			second = r
		} else if strings.Contains(r.LastUserText(), "ct-tool-turn") && first == nil {
			first = r
		}
	}
	if first == nil {
		t.Fatalf("no first generation request; types %v", evTypes(evs))
	}
	if !contains(first.ToolNames(), "Bash") {
		t.Fatalf("Bash not offered to the model; tools %v", first.ToolNames())
	}
	if second == nil {
		t.Fatalf("no follow-up request carrying the tool result; types %v", evTypes(evs))
	}
	if !bytes.Contains(second.Body, []byte("ct-tool-ok")) {
		t.Fatalf("tool result does not carry the command output: %.600s", second.Body)
	}
	done := indexOf(evs, 0, isType("generation_completed"))
	if done < 0 || dig(evs[done], "data", "toolCallsCount") != 1.0 {
		t.Fatalf("generation_completed: %v; types %v", evAt(evs, done), evTypes(evs))
	}

	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	last := msgs[len(msgs)-1]
	var tool map[string]any
	parts, _ := dig(last, "message", "parts").([]any)
	for _, p := range parts {
		if m, _ := p.(map[string]any); strings.HasPrefix(str(m["type"]), "tool-") && m["toolCallId"] == callID {
			tool = m
		}
	}
	if tool == nil {
		t.Fatalf("persisted assistant message has no tool part for %s: %v", callID, parts)
	}
	assertShape(t, "tool part", tool, obj{"type": "tool-Bash", "toolCallId": callID, "state": "output-available", "input": "object", "output": "any"})
	if !strings.Contains(assistantText(last), "ct-tool-ok") {
		t.Fatalf("final text %q", assistantText(last))
	}
}

func TestChatTurnUpstreamError(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	llm.On(func(r *mockllm.Request) bool { return r.Stream }, mockllm.Reply{Status: 400, ErrorMessage: "ct upstream refused"})
	ws := wsDial(t, "/ws/threads")
	// route: WS /ws/threads
	mark := generate(t, ws, tid, model, "ct-error-turn")
	evs := turnEvents(t, ws, mark, tid)
	i := indexOf(evs, 0, isType("generation_error"))
	if i < 0 {
		b, _ := json.Marshal(evs)
		t.Fatalf("no generation_error; types %v\n%.6000s", evTypes(evs), b)
	}
	if b, _ := json.Marshal(evs[i]); !bytes.Contains(b, []byte("ct upstream refused")) {
		t.Fatalf("generation_error lacks the upstream message: %s", b)
	}
	if indexOf(evs, 0, isType("generation_completed")) >= 0 {
		t.Fatalf("generation_completed after an upstream error; types %v", evTypes(evs))
	}
}

func TestChatTurnUnknownModel(t *testing.T) {
	c := newClient(t)
	th := ctThread(t, c, nil)
	ws := wsDial(t, "/ws/threads")
	// route: WS /ws/threads
	mark := generate(t, ws, str(th["id"]), "ct-no-such-provider:m", "hi")
	m := ws.waitFor(mark, 10*time.Second, "error or generation_error", isType("error", "generation_error"))
	assertShape(t, "error", m, obj{"type": "string", "data": "object"})
}

func TestChatCompletionsNonStream(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	llm.On(mockllm.MatchUserText("ct-proxy"), mockllm.Reply{Text: "proxied answer", Usage: &mockllm.Usage{Input: 12, Output: 2}})
	// route: POST /api/chat/completions
	v := c.post("/api/chat/completions", map[string]any{"model": model, "stream": false, "messages": userMsgs("ct-proxy hi")}).Want(200).Obj()
	assertShape(t, "chat.completion", v, obj{
		"id": "string", "object": "chat.completion", "created": "number", "model": "mock-custom",
		"choices": arr{obj{"index": 0.0, "message": obj{"role": "assistant", "content": "proxied answer"}, "finish_reason": "stop"}},
		"usage":   obj{"prompt_tokens": 12.0, "completion_tokens": 2.0, "total_tokens": 14.0},
	})
}

func TestChatCompletionsStream(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	llm.On(mockllm.MatchUserText("ct-proxy-stream"), mockllm.Reply{Text: "one two three", ChunkSize: 4})
	// route: POST /api/chat/completions
	r := c.post("/api/chat/completions", map[string]any{"model": model, "messages": userMsgs("ct-proxy-stream")}).Want(200)
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("stream Content-Type %q", ct)
	}
	var chunks []map[string]any
	sawDone := false
	sc := bufio.NewScanner(bytes.NewReader(r.Body))
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		if line == "[DONE]" {
			sawDone = true
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("bad chunk %q", line)
		}
		assertShape(t, "chunk", m, obj{"id": "string", "object": "chat.completion.chunk", "created": "number", "model": "mock-custom",
			"choices": arr{obj{"index": 0.0, "delta": "object", "finish_reason": "string|null"}}})
		chunks = append(chunks, m)
	}
	if !sawDone || len(chunks) < 3 {
		t.Fatalf("stream: %d chunks, [DONE]=%v: %s", len(chunks), sawDone, r.Body)
	}
	if dig(chunks[0], "choices", 0, "delta", "role") != "assistant" {
		t.Fatalf("first chunk is not the role chunk: %v", chunks[0])
	}
	var text strings.Builder
	for _, m := range chunks[:len(chunks)-1] {
		text.WriteString(str(dig(m, "choices", 0, "delta", "content")))
		if dig(m, "choices", 0, "finish_reason") != nil {
			t.Fatalf("finish_reason before the last chunk: %v", m)
		}
	}
	if text.String() != "one two three" || dig(chunks[len(chunks)-1], "choices", 0, "finish_reason") != "stop" {
		t.Fatalf("streamed %q, last chunk %v", text.String(), chunks[len(chunks)-1])
	}
}

func TestChatCompletionsErrors(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	// route: POST /api/chat/completions
	c.post("/api/chat/completions", map[string]any{"model": model}).Want(400)
	c.post("/api/chat/completions", map[string]any{"messages": userMsgs("x")}).Want(400)
	c.post("/api/chat/completions", map[string]any{"model": "ct-no-such-provider:m", "messages": userMsgs("x")}).Want(404)

	llm.SetDefault(mockllm.Reply{Status: 400, ErrorMessage: "ct proxy refused"})
	v := c.post("/api/chat/completions", map[string]any{"model": model, "stream": false, "messages": userMsgs("x")}).Want(500).Obj()
	assertShape(t, "completion error", v, obj{"error": obj{"message": "string", "type": "api_error"}})
}

func userMsgs(text string) []any {
	return []any{map[string]any{"id": uniq("m"), "role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}}}
}

func contains(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}

func evAt(evs []map[string]any, i int) any {
	if i < 0 || i >= len(evs) {
		return nil
	}
	return evs[i]
}
