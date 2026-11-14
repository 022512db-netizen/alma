//go:build contract

package contract

import (
	"bufio"
	"bytes"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// The Responses and Anthropic proxies convert to Chat Completions at the
// provider's baseURL; here that is a mockllm custom provider.

func TestProxyResponsesErrors(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	p, _ := ctProvider(t, c, llm, "custom")
	pid := str(p["id"])
	missing := uniq("ct-noprov")
	body := map[string]any{"model": "mock-custom", "input": "hi"}
	for _, base := range []string{"/proxy/%s/v1/responses", "/proxy/%s/responses"} {
		// route: POST /proxy/:providerId/v1/responses
		// route: POST /proxy/:providerId/responses
		r := c.post(strings.Replace(base, "%s", missing, 1), body).Want(404).Obj()
		assertShape(t, "unknown provider", r, obj{"error": obj{"message": "Provider not found: " + missing, "type": "invalid_request_error", "code": "provider_not_found"}})

		r = c.post(strings.Replace(base, "%s", pid, 1), body).Want(401).Obj()
		assertShape(t, "no key", r, obj{"error": obj{"message": "string", "type": "authentication_error", "code": "missing_api_key"}})

		ck := newClient(t)
		ck.hdr.Set("Authorization", "Bearer ct-key")
		r = ck.post(strings.Replace(base, "%s", pid, 1), map[string]any{"model": "m", "input": "hi", "temperature": 5}).Want(400).Obj()
		assertShape(t, "bad temperature", r, obj{"error": obj{"message": "Invalid request body", "details": arr{obj{"path": "array", "message": "string"}}}})
		ck.post(strings.Replace(base, "%s", pid, 1), map[string]any{"model": "m", "input": 7}).Want(400)
	}
	if n := len(llm.Requests()); n != 0 {
		t.Fatalf("rejected proxy requests reached the provider %d times", n)
	}

	// No model in the request: the provider's first enabled model is used.
	ck := newClient(t)
	ck.hdr.Set("Authorization", "Bearer ct-key")
	ck.post("/proxy/"+esc(pid)+"/v1/responses", map[string]any{"input": "hi"}).Want(200)
	if reqs := llm.Requests(); len(reqs) != 1 || reqs[0].Model != "mock-custom" {
		t.Fatalf("model-less request upstream: %+v", reqs)
	}
}

func responsesText(resp map[string]any) string {
	var b strings.Builder
	out, _ := resp["output"].([]any)
	for _, item := range out {
		content, _ := dig(item, "content").([]any)
		for _, part := range content {
			if dig(part, "type") == "output_text" {
				b.WriteString(str(dig(part, "text")))
			}
		}
	}
	return b.String()
}

func TestProxyResponsesConverted(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	p, _ := ctProvider(t, c, llm, "custom")
	pid := str(p["id"])
	ck := newClient(t)
	ck.hdr.Set("Authorization", "Bearer ct-proxy-key")

	for i, path := range []string{"/proxy/" + esc(pid) + "/v1/responses", "/proxy/" + esc(pid) + "/responses"} {
		// route: POST /proxy/:providerId/v1/responses
		// route: POST /proxy/:providerId/responses
		text := "ct responses answer " + string(rune('a'+i))
		llm.Enqueue(mockllm.Reply{Text: text})
		r := ck.post(path, map[string]any{"model": "mock-custom", "input": "hello proxy", "instructions": "be brief"}).Want(200).Obj()
		assertShape(t, "response", r, obj{"id": "string", "object": "response", "status": "completed", "model": "string", "output": "array"})
		if got := responsesText(r); got != text {
			t.Fatalf("%s: output text %q, want %q", path, got, text)
		}
		reqs := llm.Requests()
		if len(reqs) != i+1 {
			t.Fatalf("%s: %d upstream requests, want %d", path, len(reqs), i+1)
		}
		req := reqs[i]
		if req.Kind != mockllm.KindChat || req.Model != "mock-custom" || req.Header.Get("Authorization") != "Bearer ct-proxy-key" {
			t.Fatalf("%s: upstream request kind=%s model=%s auth=%q", path, req.Kind, req.Model, req.Header.Get("Authorization"))
		}
		if !strings.Contains(string(req.Body), "be brief") {
			t.Fatalf("instructions not forwarded: %s", req.Body)
		}
	}

	// Streaming: SSE data events ending in response.completed.
	llm.Enqueue(mockllm.Reply{Text: "streamed answer"})
	r := ck.post("/proxy/"+esc(pid)+"/v1/responses", map[string]any{"model": "mock-custom", "input": "stream me", "stream": true}).Want(200)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream Content-Type %q", r.Header.Get("Content-Type"))
	}
	evs := sseData(t, r.Body)
	var deltas strings.Builder
	for _, e := range evs {
		if e["type"] == "response.output_text.delta" {
			deltas.WriteString(str(e["delta"]))
		}
	}
	if len(evs) == 0 || evs[0]["type"] != "response.created" || evs[len(evs)-1]["type"] != "response.completed" {
		t.Fatalf("stream events %v", eventTypes(evs))
	}
	if deltas.String() != "streamed answer" {
		t.Fatalf("stream deltas %q", deltas.String())
	}
	if got := responsesText(dig(evs[len(evs)-1], "response").(map[string]any)); got != "streamed answer" {
		t.Fatalf("completed response text %q", got)
	}
}

// anthropicSSE parses `event:`/`data:` pairs and checks they agree.
func anthropicSSE(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	var out []map[string]any
	var event string
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			ev := sseData(t, []byte(line))
			if len(ev) == 1 {
				if str(ev[0]["type"]) != event {
					t.Fatalf("SSE event: %q carries data type %q", event, ev[0]["type"])
				}
				out = append(out, ev[0])
			}
		}
	}
	return out
}

func TestAnthropicProxy(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	p, _ := ctProvider(t, c, llm, "custom")
	pid := str(p["id"])
	path := "/anthropic-proxy/" + esc(pid) + "/v1/messages"
	msg := func(extra map[string]any) map[string]any {
		b := map[string]any{"model": "mock-custom", "max_tokens": 64, "messages": []any{map[string]any{"role": "user", "content": "hello anthropic"}}}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}

	// route: POST /anthropic-proxy/:providerId/v1/messages
	missing := uniq("ct-noprov")
	assertShape(t, "unknown provider", c.post("/anthropic-proxy/"+missing+"/v1/messages", msg(nil)).Want(404).Obj(),
		obj{"type": "error", "error": obj{"type": "invalid_request_error", "message": "Provider not found: " + missing}})
	for _, bad := range []map[string]any{msg(map[string]any{"max_tokens": 0}), msg(map[string]any{"max_tokens": 1.5}), msg(map[string]any{"max_tokens": nil}), msg(map[string]any{"messages": nil}), msg(map[string]any{"model": 5})} {
		assertShape(t, "invalid body", c.post(path, bad).Want(400).Obj(),
			obj{"type": "error", "error": obj{"type": "invalid_request_error", "message": "Invalid request body", "details": "array"}})
	}
	if n := len(llm.Requests()); n != 0 {
		t.Fatalf("rejected requests reached the provider %d times", n)
	}

	// The provider's stored key is used, not the caller's header.
	llm.Enqueue(mockllm.Reply{Text: "ct anthropic answer"})
	ck := newClient(t)
	ck.hdr.Set("x-api-key", "caller-key")
	ck.hdr.Set("Authorization", "Bearer caller-key")
	r := ck.post(path, msg(nil)).Want(200).Obj()
	assertShape(t, "message", r, obj{"id": "string", "type": "message", "role": "assistant", "content": arr{obj{"type": "string"}}, "stop_reason": "string|null", "usage": obj{"input_tokens": "number", "output_tokens": "number"}})
	if str(dig(r, "content", 0, "text")) != "ct anthropic answer" {
		t.Fatalf("anthropic content %v", r["content"])
	}
	req := llm.RequestsOf(mockllm.KindChat)
	if len(req) != 1 || req[0].Header.Get("Authorization") != "Bearer ct-key" || req[0].Model != "mock-custom" {
		t.Fatalf("upstream requests %d (auth %q)", len(req), func() string {
			if len(req) > 0 {
				return req[0].Header.Get("Authorization")
			}
			return ""
		}())
	}

	// Streaming: event:/data: pairs from message_start to message_stop.
	llm.Enqueue(mockllm.Reply{Text: "ct streamed"})
	sr := c.post(path, msg(map[string]any{"stream": true})).Want(200)
	if !strings.HasPrefix(sr.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream Content-Type %q", sr.Header.Get("Content-Type"))
	}
	evs := anthropicSSE(t, sr.Body)
	var text strings.Builder
	for _, e := range evs {
		if e["type"] == "content_block_delta" && dig(e, "delta", "type") == "text_delta" {
			text.WriteString(str(dig(e, "delta", "text")))
		}
	}
	if len(evs) == 0 || evs[0]["type"] != "message_start" || evs[len(evs)-1]["type"] != "message_stop" || text.String() != "ct streamed" {
		t.Fatalf("anthropic stream %v text %q", eventTypes(evs), text.String())
	}

	// A provider without a stored key cannot be proxied.
	nokey := uniq("ct-nokey")
	c.post("/api/providers", map[string]any{"id": nokey, "name": "CT nokey", "type": "custom", "apiKey": "", "baseURL": llm.URL + "/v1", "enabled": true, "models": []string{"mock-custom"}}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(nokey)) })
	assertShape(t, "no key", c.post("/anthropic-proxy/"+esc(nokey)+"/v1/messages", msg(nil)).Want(401).Obj(),
		obj{"type": "error", "error": obj{"type": "authentication_error", "message": "Provider CT nokey has no API key configured."}})
}
