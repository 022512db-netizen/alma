//go:build contract

package contract

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B5: turns of the request shapes, API formats and flows the Go-turn
// allow-list admits in B5. Each runs the same in node and go modes.

// b5Provider creates a provider like ctProvider with extra fields merged
// into the create body, and enables its one model with tool use (and any
// extra model fields).
func b5Provider(t *testing.T, c *ctClient, llm *mockllm.Server, typ string, extra, modelExtra map[string]any) string {
	t.Helper()
	id := uniq("ct-b5-" + typ)
	model := "mock-" + typ
	body := map[string]any{
		"id": id, "name": "CT B5 " + typ, "type": typ, "apiKey": "ct-key", "baseURL": llm.URL + "/v1",
		"enabled": true, "models": []string{model},
	}
	for k, v := range extra {
		body[k] = v
	}
	c.post("/api/providers", body).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	entry := map[string]any{"id": model, "capabilityOverrides": map[string]any{"functionCalling": true}}
	for k, v := range modelExtra {
		entry[k] = v
	}
	c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{model}, "availableModels": []any{entry}}).Want(200)
	return id + ":" + model
}

// b5ToolTurn runs a turn whose first step calls Bash and whose second
// answers, then a follow-up turn, and returns the three generation
// requests of kind.
func b5ToolTurn(t *testing.T, c *ctClient, llm *mockllm.Server, model string, kind mockllm.Kind, tag string) (first, second, follow mockllm.Request) {
	t.Helper()
	first, second, follow = b5ToolTurnRaw(t, c, llm, model, kind, tag)
	callID := "call_" + strings.ReplaceAll(tag, "-", "_")
	if !bytes.Contains(follow.Body, []byte("The tool said "+tag+"-ok.")) || !bytes.Contains(follow.Body, []byte(callID)) {
		t.Fatalf("follow-up does not replay the tool turn: %.800s", follow.Body)
	}
	return first, second, follow
}

// b5ToolTurnRaw is b5ToolTurn without the check that the follow-up replays
// the tool turn's content (a stored Responses turn replays item references).
func b5ToolTurnRaw(t *testing.T, c *ctClient, llm *mockllm.Server, model string, kind mockllm.Kind, tag string) (first, second, follow mockllm.Request) {
	t.Helper()
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	callID := "call_" + strings.ReplaceAll(tag, "-", "_")
	reply := "The tool said " + tag + "-ok."
	// Gemini's functionCall has no id: the SDK makes one up, and the
	// functionResponse answers by name, so a Google tool result is the
	// request that carries a functionResponse.
	hasResult := func(r *mockllm.Request) bool {
		if kind == mockllm.KindGoogle {
			return bytes.Contains(r.Body, []byte(`"functionResponse"`))
		}
		return r.HasToolResult(callID)
	}
	llm.On(func(r *mockllm.Request) bool {
		return r.Stream && hasResult(r) && !strings.Contains(r.LastUserText(), tag+"-two")
	},
		mockllm.Reply{Text: reply})
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-one") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: callID, Name: "Bash", Args: `{"command":"echo ` + tag + `-ok","description":"contract test"}`}},
	})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-two") }, mockllm.Reply{Text: "second"})

	ws := wsDial(t, "/ws/threads")
	evs := turnEvents(t, ws, generate(t, ws, tid, model, tag+"-one"), tid)
	done := indexOf(evs, 0, isType("generation_completed"))
	if done < 0 || dig(evs[done], "data", "toolCallsCount") != 1.0 {
		t.Fatalf("tool turn: %v; types %v", evAt(evs, done), evTypes(evs))
	}
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 2 || !strings.Contains(assistantText(msgs[1]), reply) {
		t.Fatalf("persisted %d messages: %v", len(msgs), msgs)
	}
	var tool map[string]any
	parts, _ := dig(msgs[1], "message", "parts").([]any)
	for _, p := range parts {
		if m, _ := p.(map[string]any); m["toolCallId"] == callID || kind == mockllm.KindGoogle && m["type"] == "tool-Bash" {
			tool = m
		}
	}
	wantID := any(callID)
	if kind == mockllm.KindGoogle {
		wantID = "string"
	}
	assertShape(t, "tool part", tool, obj{"type": "tool-Bash", "toolCallId": wantID, "state": "output-available", "input": "object", "output": "any"})

	evs = turnEvents(t, ws, generate(t, ws, tid, model, tag+"-two"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("follow-up did not complete; types %v", evTypes(evs))
	}
	var got [3]*mockllm.Request
	reqs := llm.RequestsOf(kind)
	for i := range reqs {
		r := &reqs[i]
		switch {
		case !r.Stream:
		case strings.Contains(r.LastUserText(), tag+"-two"):
			got[2] = r
		case hasResult(r):
			got[1] = r
		case strings.Contains(r.LastUserText(), tag+"-one") && got[0] == nil:
			got[0] = r
		}
	}
	for i, r := range got {
		if r == nil {
			t.Fatalf("no %s request #%d for %s (%d requests)", kind, i, tag, len(reqs))
		}
	}
	if !bytes.Contains(got[1].Body, []byte(tag+"-ok")) {
		t.Fatalf("tool result does not carry the command output: %.600s", got[1].Body)
	}
	return *got[0], *got[1], *got[2]
}

// Provider customHeaders reach every request of a custom openai-chat turn
// (a custom Authorization replaces the SDK's), useMaxCompletionTokens
// renames max_tokens and spreads the custom headers over the SDK's
// lowercase record — so a mixed-case name is sent twice, joined with ", "
// as fetch's Headers does — and the model's own customHeaders / extraBody
// are not applied to chat turns (only ai-model.ts utility calls read them).
func TestB5CustomHeadersMaxCompletionTokens(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "custom",
		map[string]any{"apiFormat": "openai-chat", "useMaxCompletionTokens": true,
			"customHeaders": `{"X-Ct-Org":"acme","authorization":"Bearer ct-custom"}`},
		map[string]any{"customHeaders": `{"X-Ct-Model":"m"}`, "extraBody": `{"ct_extra":true}`,
			"capabilityOverrides": map[string]any{"functionCalling": true, "maxOutputTokens": 777}})
	first, second, follow := b5ToolTurn(t, c, llm, model, mockllm.KindChat, "ct-b5-hdr")
	for i, r := range []mockllm.Request{first, second, follow} {
		if got := r.Header.Values("X-Ct-Org"); len(got) != 1 || got[0] != "acme, acme" {
			t.Fatalf("request %d X-Ct-Org %q", i, got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer ct-custom" {
			t.Fatalf("request %d Authorization %q", i, got)
		}
		if r.Header.Get("X-Ct-Model") != "" || bytes.Contains(r.Body, []byte("ct_extra")) {
			t.Fatalf("request %d carries the model's headers/extraBody: %v %.300s", i, r.Header, r.Body)
		}
		if _, ok := r.JSON["max_tokens"]; ok || r.JSON["max_completion_tokens"] != 777.0 {
			t.Fatalf("request %d max tokens: %v / %v", i, r.JSON["max_tokens"], r.JSON["max_completion_tokens"])
		}
	}
	// Without useMaxCompletionTokens the headers are the SDK's own record:
	// one X-Ct-Org, max_tokens kept.
	model = b5Provider(t, c, llm, "custom",
		map[string]any{"apiFormat": "openai-chat", "customHeaders": `{"X-Ct-Org":"acme","authorization":"Bearer ct-custom"}`},
		map[string]any{"capabilityOverrides": map[string]any{"functionCalling": true, "maxOutputTokens": 777}})
	first, _, _ = b5ToolTurn(t, c, llm, model, mockllm.KindChat, "ct-b5-hdr2")
	if got := first.Header.Values("X-Ct-Org"); len(got) != 1 || got[0] != "acme" || first.Header.Get("Authorization") != "Bearer ct-custom" {
		t.Fatalf("plain custom headers %v", first.Header)
	}
	if first.JSON["max_tokens"] != 777.0 {
		t.Fatalf("max_tokens %v", first.JSON["max_tokens"])
	}
	// Unparsable customHeaders mean none (Node logs the parse failure).
	model = b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-chat", "customHeaders": `{nope`}, nil)
	first, _, _ = b5ToolTurn(t, c, llm, model, mockllm.KindChat, "ct-b5-hdr3")
	if first.Header.Get("Authorization") != "Bearer ct-key" {
		t.Fatalf("unparsable headers: %v", first.Header)
	}
}

// An 'openai' provider turn goes through the Responses API (openai(modelId)
// is the Responses model in @ai-sdk/openai 4), including a tool round and
// the replay of the tool turn.
func TestB5OpenAIProviderResponses(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	first, _, _ := b5ToolTurn(t, c, llm, model, mockllm.KindResponses, "ct-b5-oai")
	if first.Path != "/v1/responses" || first.Header.Get("Authorization") != "Bearer ct-key" || first.JSON["store"] != false {
		t.Fatalf("request %s store=%v headers=%v", first.Path, first.JSON["store"], first.Header)
	}
}

// A custom provider in the openai-responses format sends its customHeaders
// through the Responses API.
func TestB5CustomResponsesFormat(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-responses", "customHeaders": `{"X-Ct-Org":"acme"}`}, nil)
	first, second, _ := b5ToolTurn(t, c, llm, model, mockllm.KindResponses, "ct-b5-cresp")
	for _, r := range []mockllm.Request{first, second} {
		if r.Path != "/v1/responses" || r.Header.Get("X-Ct-Org") != "acme" {
			t.Fatalf("request %s headers=%v", r.Path, r.Header)
		}
	}
	// isResponseAPI without apiFormat is the same format.
	model = b5Provider(t, c, llm, "custom", map[string]any{"isResponseAPI": true}, nil)
	b5ToolTurn(t, c, llm, model, mockllm.KindResponses, "ct-b5-cresp2")
}

// A custom provider in the anthropic format uses the Messages API with its
// customHeaders and without the anthropic provider's beta header.
func TestB5CustomAnthropicFormat(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "anthropic", "customHeaders": `{"X-Ct-Org":"acme"}`}, nil)
	first, second, _ := b5ToolTurn(t, c, llm, model, mockllm.KindAnthropic, "ct-b5-cant")
	for _, r := range []mockllm.Request{first, second} {
		if r.Path != "/v1/messages" || r.Header.Get("x-api-key") != "ct-key" || r.Header.Get("X-Ct-Org") != "acme" || r.Header.Get("anthropic-beta") != "" {
			t.Fatalf("request %s headers=%v", r.Path, r.Header)
		}
	}
}

// An image and a text file in the user message reach the model as the
// SDK's image part and Node's text conversion, the same in both modes.
func TestB5BinaryContentHistory(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-chat"},
		map[string]any{"capabilityOverrides": map[string]any{"functionCalling": true, "vision": true}})
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	png := base64.StdEncoding.EncodeToString(mcPNG)
	txt := base64.StdEncoding.EncodeToString([]byte("ct-b5 notes: hello"))
	llm.On(tfStream("ct-b5-bin"), mockllm.Reply{Text: "seen"})
	ws := wsDial(t, "/ws/threads")
	mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "enabledMCPServerIds": []any{},
		"userMessage": map[string]any{"role": "user", "parts": []any{
			map[string]any{"type": "file", "mediaType": "image/png", "filename": "dot.png", "url": "data:image/png;base64," + png},
			map[string]any{"type": "file", "mediaType": "text/plain", "filename": "notes.txt", "url": "data:text/plain;base64," + txt},
			map[string]any{"type": "text", "text": "ct-b5-bin describe"},
		}}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("binary turn did not complete; types %v", evTypes(evs))
	}
	var req *mockllm.Request
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if r.Stream && strings.Contains(r.LastUserText(), "ct-b5-bin") {
			req = &r
		}
	}
	if req == nil {
		t.Fatal("no request for the binary turn")
	}
	msgs, _ := req.JSON["messages"].([]any)
	last, _ := json.Marshal(msgs[len(msgs)-1])
	if !bytes.Contains(last, []byte(`"image_url":{"url":"data:image/png;base64,`+png+`"}`)) ||
		!bytes.Contains(last, []byte("ct-b5 notes: hello")) {
		t.Fatalf("user message on the wire: %s", last)
	}
}

// A retry whose first attempt streams nothing rolls the provisional
// replacement back and the next attempt takes the slot: the thread ends
// with the retried answer on the active path and the original kept
// off-path, the same in both modes.
func TestB5RetryEmptyStreamRollback(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	llm.Once(tfStream("ct-b5-retry"), mockllm.Reply{Text: "first answer"})
	llm.Once(tfStream("ct-b5-retry"), mockllm.Reply{})
	llm.On(tfStream("ct-b5-retry"), mockllm.Reply{Text: "retried answer"})
	u, a1, _ := tfTurn(t, ws, tid, model, "ct-b5-retry")

	mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "retryOfMessageId": a1, "enabledMCPServerIds": []any{}})
	evs := turnEvents(t, ws, mark, tid)
	done := indexOf(evs, 0, isType("generation_completed"))
	if done < 0 {
		t.Fatalf("retry did not complete; types %v", evTypes(evs))
	}
	final := str(dig(evs[done], "data", "assistantMessageId"))
	ids, rows := tfRows(t, c, tid)
	if !tfEq(ids, []string{u, final}) || assistantText(rows[final]) != "retried answer" {
		t.Fatalf("after retry: %v (final %s)", ids, final)
	}
	if ap := t2ActivePath(t, c, tid); !tfEq(ap, []string{u, final}) {
		t.Fatalf("activePath after retry %v", ap)
	}
	if all := tfAll(t, c, tid); !tfEq(all, []string{u, a1, final}) {
		t.Fatalf("all rows after retry: %v (a1 %s final %s)", all, a1, final)
	}
}
