package mockllm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func post(t *testing.T, url string, header map[string]string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

type sseEvent struct {
	event string
	data  string
}

func readSSE(t *testing.T, r io.Reader) []sseEvent {
	t.Helper()
	var out []sseEvent
	var cur sseEvent
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if cur.data != "" {
				out = append(out, cur)
			}
			cur = sseEvent{}
		case strings.HasPrefix(line, "event: "):
			cur.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			cur.data = strings.TrimPrefix(line, "data: ")
		}
	}
	return out
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return m
}

func dig(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k >= len(a) {
				return nil
			}
			v = a[k]
		}
	}
	return v
}

func TestChatStreamTextReasoningToolsUsage(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Reasoning: "think hard", Text: "hello world", ToolCalls: []ToolCall{{Name: "Read", Args: `{"path":"a.txt"}`}}, Usage: &Usage{Input: 10, Output: 5, Reasoning: 2}})
	resp := post(t, s.URL+"/v1/chat/completions", nil, map[string]any{
		"model": "m1", "stream": true,
		"messages": []any{map[string]any{"role": "user", "content": "hi there"}},
		"tools":    []any{map[string]any{"type": "function", "function": map[string]any{"name": "Read"}}},
	})
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type %q", ct)
	}
	evs := readSSE(t, resp.Body)
	if evs[len(evs)-1].data != "[DONE]" {
		t.Fatalf("last event %q", evs[len(evs)-1].data)
	}
	var text, reasoning, args, name, finish string
	var usage map[string]any
	for _, e := range evs[:len(evs)-1] {
		m := decode(t, e.data)
		if m["object"] != "chat.completion.chunk" || m["model"] != "m1" {
			t.Fatalf("chunk %v", m)
		}
		if u, ok := m["usage"].(map[string]any); ok {
			usage = u
			continue
		}
		d, _ := dig(m, "choices", 0, "delta").(map[string]any)
		if c, ok := d["content"].(string); ok {
			text += c
		}
		if c, ok := d["reasoning_content"].(string); ok {
			reasoning += c
		}
		if tc, ok := dig(d, "tool_calls", 0).(map[string]any); ok {
			if n, ok := dig(tc, "function", "name").(string); ok {
				name = n
				if tc["id"] == nil {
					t.Fatal("first tool_call delta has no id")
				}
			}
			a, _ := dig(tc, "function", "arguments").(string)
			args += a
		}
		if f, ok := dig(m, "choices", 0, "finish_reason").(string); ok {
			finish = f
		}
	}
	if text != "hello world" || reasoning != "think hard" || name != "Read" || args != `{"path":"a.txt"}` || finish != "tool_calls" {
		t.Fatalf("text=%q reasoning=%q name=%q args=%q finish=%q", text, reasoning, name, args, finish)
	}
	if usage["prompt_tokens"] != 10.0 || usage["completion_tokens"] != 5.0 || dig(usage, "completion_tokens_details", "reasoning_tokens") != 2.0 {
		t.Fatalf("usage %v", usage)
	}
	reqs := s.Requests()
	if len(reqs) != 1 || reqs[0].Kind != KindChat || !reqs[0].Stream || reqs[0].Model != "m1" {
		t.Fatalf("recorded %+v", reqs)
	}
	if got := reqs[0].LastUserText(); got != "hi there" {
		t.Fatalf("LastUserText %q", got)
	}
	if got := reqs[0].ToolNames(); len(got) != 1 || got[0] != "Read" {
		t.Fatalf("ToolNames %v", got)
	}
}

func TestChatNonStream(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{ToolCalls: []ToolCall{{ID: "call_x", Name: "Bash", Args: `{"cmd":"ls"}`}}})
	resp := post(t, s.URL+"/api/v3/chat/completions", nil, map[string]any{"model": "m", "messages": []any{}})
	m := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	if m["object"] != "chat.completion" || dig(m, "choices", 0, "finish_reason") != "tool_calls" ||
		dig(m, "choices", 0, "message", "tool_calls", 0, "id") != "call_x" ||
		dig(m, "choices", 0, "message", "tool_calls", 0, "function", "arguments") != `{"cmd":"ls"}` ||
		dig(m, "usage", "total_tokens") == nil {
		t.Fatalf("%v", m)
	}
	// The queue is empty: the default reply.
	resp = post(t, s.URL+"/v1/chat/completions", nil, map[string]any{"model": "m", "messages": []any{}})
	m = map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	if dig(m, "choices", 0, "message", "content") != DefaultText || dig(m, "choices", 0, "finish_reason") != "stop" {
		t.Fatalf("%v", m)
	}
}

func TestResponsesStream(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Reasoning: "plan", Text: "done here", ToolCalls: []ToolCall{{Name: "Glob", Args: `{"p":"*"}`}}})
	resp := post(t, s.URL+"/v1/responses", nil, map[string]any{"model": "gpt-x", "stream": true, "input": []any{
		map[string]any{"role": "user", "content": []any{map[string]any{"type": "input_text", "text": "q1"}}},
	}})
	evs := readSSE(t, resp.Body)
	var types []string
	var text, reasoning, args string
	for i, e := range evs {
		m := decode(t, e.data)
		typ := m["type"].(string)
		if e.event != typ || m["sequence_number"] != float64(i) {
			t.Fatalf("event %d: %q %v", i, e.event, m)
		}
		types = append(types, typ)
		switch typ {
		case "response.output_text.delta":
			text += m["delta"].(string)
		case "response.reasoning_summary_text.delta":
			reasoning += m["delta"].(string)
		case "response.function_call_arguments.delta":
			args += m["delta"].(string)
		case "response.completed":
			if dig(m, "response", "usage", "input_tokens") == nil || dig(m, "response", "status") != "completed" {
				t.Fatalf("completed %v", m)
			}
		}
	}
	if types[0] != "response.created" || types[len(types)-1] != "response.completed" {
		t.Fatalf("types %v", types)
	}
	if text != "done here" || reasoning != "plan" || args != `{"p":"*"}` {
		t.Fatalf("text=%q reasoning=%q args=%q", text, reasoning, args)
	}
	if got := s.Requests()[0].LastUserText(); got != "q1" {
		t.Fatalf("LastUserText %q", got)
	}
}

func TestResponsesNonStream(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Text: "x", FinishReason: "length"})
	resp := post(t, s.URL+"/v1/responses", nil, map[string]any{"model": "gpt-x", "input": "hi"})
	m := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	if m["status"] != "incomplete" || dig(m, "incomplete_details", "reason") != "max_output_tokens" ||
		dig(m, "output", 0, "content", 0, "text") != "x" {
		t.Fatalf("%v", m)
	}
	if got := s.Requests()[0].LastUserText(); got != "hi" {
		t.Fatalf("LastUserText %q", got)
	}
}

func TestAnthropicStream(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Reasoning: "mull", Text: "answer", ToolCalls: []ToolCall{{Name: "Write", Args: `{"a":1}`}}})
	resp := post(t, s.URL+"/v1/messages", map[string]string{"x-api-key": "k", "anthropic-version": "2023-06-01"}, map[string]any{
		"model": "claude-x", "stream": true, "max_tokens": 100,
		"messages": []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "yo"}}}},
		"tools":    []any{map[string]any{"name": "Write", "input_schema": map[string]any{}}},
	})
	evs := readSSE(t, resp.Body)
	var types, blocks []string
	var text, thinking, sig, args, stop string
	for _, e := range evs {
		m := decode(t, e.data)
		typ := m["type"].(string)
		if e.event != typ {
			t.Fatalf("event %q data type %q", e.event, typ)
		}
		types = append(types, typ)
		switch typ {
		case "content_block_start":
			blocks = append(blocks, dig(m, "content_block", "type").(string))
		case "content_block_delta":
			d := m["delta"].(map[string]any)
			switch d["type"] {
			case "text_delta":
				text += d["text"].(string)
			case "thinking_delta":
				thinking += d["thinking"].(string)
			case "signature_delta":
				sig = d["signature"].(string)
			case "input_json_delta":
				args += d["partial_json"].(string)
			}
		case "message_delta":
			stop = dig(m, "delta", "stop_reason").(string)
		}
	}
	if types[0] != "message_start" || types[len(types)-1] != "message_stop" {
		t.Fatalf("types %v", types)
	}
	if strings.Join(blocks, ",") != "thinking,text,tool_use" || text != "answer" || thinking != "mull" || sig == "" || args != `{"a":1}` || stop != "tool_use" {
		t.Fatalf("blocks=%v text=%q thinking=%q sig=%q args=%q stop=%q", blocks, text, thinking, sig, args, stop)
	}
	r := s.Requests()[0]
	if r.Kind != KindAnthropic || r.LastUserText() != "yo" || len(r.ToolNames()) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestAnthropicNonStreamAndModels(t *testing.T) {
	s := New()
	defer s.Close()
	s.SetModels("claude-a", "claude-b")
	resp := post(t, s.URL+"/v1/messages", nil, map[string]any{"model": "claude-a", "messages": []any{}})
	m := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	if m["type"] != "message" || m["stop_reason"] != "end_turn" || dig(m, "content", 0, "text") != DefaultText {
		t.Fatalf("%v", m)
	}
	req, _ := http.NewRequest(http.MethodGet, s.URL+"/v1/models", nil)
	req.Header.Set("anthropic-version", "2023-06-01")
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	m = map[string]any{}
	json.NewDecoder(r2.Body).Decode(&m)
	if dig(m, "data", 1, "id") != "claude-b" || dig(m, "data", 0, "type") != "model" || m["has_more"] != false {
		t.Fatalf("%v", m)
	}
}

func TestGoogleStreamAndNonStream(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Reasoning: "hmm", Text: "a b", ToolCalls: []ToolCall{{Name: "f", Args: `{"x":2}`}}}, Reply{Text: "plain"})
	body := map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "gq"}}}}}
	resp := post(t, s.URL+"/v1beta/models/gemini-x:streamGenerateContent?alt=sse", nil, body)
	evs := readSSE(t, resp.Body)
	var text, thought string
	var call map[string]any
	var finish any
	for _, e := range evs {
		m := decode(t, e.data)
		parts, _ := dig(m, "candidates", 0, "content", "parts").([]any)
		for _, p := range parts {
			pm := p.(map[string]any)
			if fc, ok := pm["functionCall"].(map[string]any); ok {
				call = fc
			} else if pm["thought"] == true {
				thought += pm["text"].(string)
			} else {
				text += pm["text"].(string)
			}
		}
		if f := dig(m, "candidates", 0, "finishReason"); f != nil {
			finish = f
			if m["usageMetadata"] == nil {
				t.Fatal("final chunk without usageMetadata")
			}
		}
	}
	if text != "a b" || thought != "hmm" || call["name"] != "f" || dig(call, "args", "x") != 2.0 || finish != "STOP" {
		t.Fatalf("text=%q thought=%q call=%v finish=%v", text, thought, call, finish)
	}
	r := s.Requests()[0]
	if r.Kind != KindGoogle || !r.Stream || r.Model != "gemini-x" || r.LastUserText() != "gq" {
		t.Fatalf("%+v", r)
	}
	resp = post(t, s.URL+"/v1beta/models/gemini-x:generateContent", nil, body)
	m := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	if dig(m, "candidates", 0, "content", "parts", 0, "text") != "plain" {
		t.Fatalf("%v", m)
	}
}

func TestErrors(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(
		Reply{Status: 429, ErrorMessage: "slow down", Header: http.Header{"Retry-After": {"1"}}},
		Reply{Status: 500},
		Reply{Status: 429},
		Reply{Status: 503, ErrorBody: "upstream sad"},
	)
	resp := post(t, s.URL+"/v1/chat/completions", nil, map[string]any{"model": "m"})
	m := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "1" || dig(m, "error", "message") != "slow down" {
		t.Fatalf("%d %v", resp.StatusCode, m)
	}
	resp = post(t, s.URL+"/v1/messages", nil, map[string]any{"model": "m"})
	m = map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	if resp.StatusCode != 500 || m["type"] != "error" || dig(m, "error", "type") != "api_error" {
		t.Fatalf("%d %v", resp.StatusCode, m)
	}
	resp = post(t, s.URL+"/v1beta/models/g:generateContent", nil, map[string]any{})
	m = map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	if resp.StatusCode != 429 || dig(m, "error", "status") != "RESOURCE_EXHAUSTED" {
		t.Fatalf("%d %v", resp.StatusCode, m)
	}
	resp = post(t, s.URL+"/v1/responses", nil, map[string]any{})
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 503 || string(b) != "upstream sad" {
		t.Fatalf("%d %q", resp.StatusCode, b)
	}
}

func TestMalformed(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Text: "partial", Malformed: true}, Reply{Malformed: true})
	resp := post(t, s.URL+"/v1/chat/completions", nil, map[string]any{"model": "m", "stream": true})
	evs := readSSE(t, resp.Body)
	last := evs[len(evs)-1].data
	if json.Valid([]byte(last)) || last == "[DONE]" {
		t.Fatalf("stream ended with %q", last)
	}
	resp = post(t, s.URL+"/v1/chat/completions", nil, map[string]any{"model": "m"})
	b, _ := io.ReadAll(resp.Body)
	if json.Valid(b) {
		t.Fatalf("non-stream body is valid JSON: %q", b)
	}
}

func TestRulesBeatQueue(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Text: "queued"})
	s.Once(MatchUserText("special"), Reply{Text: "ruled"})
	s.On(MatchModel("always"), Reply{Text: "model rule"})
	ask := func(model, user string) string {
		resp := post(t, s.URL+"/v1/chat/completions", nil, map[string]any{"model": model, "messages": []any{map[string]any{"role": "user", "content": user}}})
		m := map[string]any{}
		json.NewDecoder(resp.Body).Decode(&m)
		return dig(m, "choices", 0, "message", "content").(string)
	}
	if got := ask("m", "a special one"); got != "ruled" {
		t.Fatal(got)
	}
	if got := ask("m", "a special one"); got != "queued" { // Once is spent
		t.Fatal(got)
	}
	if got := ask("always", "x"); got != "model rule" {
		t.Fatal(got)
	}
	if got := ask("m", "x"); got != DefaultText {
		t.Fatal(got)
	}
	s.SetDefault(Reply{Text: "dflt"})
	if got := ask("m", "x"); got != "dflt" {
		t.Fatal(got)
	}
}

func TestModelsAndEmbeddings(t *testing.T) {
	s := New()
	defer s.Close()
	s.SetModels("a", "b")
	s.SetEmbeddingDims(4)
	r, err := http.Get(s.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	json.NewDecoder(r.Body).Decode(&m)
	r.Body.Close()
	if m["object"] != "list" || dig(m, "data", 1, "id") != "b" {
		t.Fatalf("%v", m)
	}
	r, err = http.Get(s.URL + "/v1beta/models")
	if err != nil {
		t.Fatal(err)
	}
	m = map[string]any{}
	json.NewDecoder(r.Body).Decode(&m)
	r.Body.Close()
	if dig(m, "models", 0, "name") != "models/a" {
		t.Fatalf("%v", m)
	}
	resp := post(t, s.URL+"/v1/embeddings", nil, map[string]any{"model": "e", "input": []any{"x", "y"}})
	m = map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	v0, _ := dig(m, "data", 0, "embedding").([]any)
	v1, _ := dig(m, "data", 1, "embedding").([]any)
	if len(v0) != 4 || len(v1) != 4 || v0[0] == v1[0] && v0[1] == v1[1] {
		t.Fatalf("%v", m)
	}
	if e := Embedding("x", 4); e[0] != v0[0] {
		t.Fatalf("not deterministic: %v vs %v", e, v0)
	}
	resp = post(t, s.URL+"/v1beta/models/te:batchEmbedContents", nil, map[string]any{"requests": []any{
		map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": "x"}}}},
	}})
	m = map[string]any{}
	json.NewDecoder(resp.Body).Decode(&m)
	if vs, _ := dig(m, "embeddings", 0, "values").([]any); len(vs) != 4 || vs[0] != v0[0] {
		t.Fatalf("%v", m)
	}
	if n := len(s.RequestsOf(KindModels)); n != 2 {
		t.Fatalf("models requests %d", n)
	}
}

func TestHoldUntilClientGoesAway(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Text: "streaming forever", Hold: true})
	ctx, cancel := context.WithCancel(context.Background())
	b, _ := json.Marshal(map[string]any{"model": "m", "stream": true})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/v1/chat/completions", bytes.NewReader(b))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(resp.Body)
		got <- string(data)
	}()
	select {
	case <-got:
		t.Fatal("held stream finished on its own")
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	select {
	case data := <-got:
		if strings.Contains(data, "[DONE]") || !strings.Contains(data, "streaming") {
			t.Fatalf("body %q", data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not end after cancel")
	}
	if !s.WaitAborts(2*time.Second, 1) || s.Aborts() != 1 {
		t.Fatalf("aborts %d, want 1", s.Aborts())
	}
}

func TestStallCountsAbort(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Text: "never sent", Stall: true})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	b, _ := json.Marshal(map[string]any{"model": "m", "stream": true})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/v1/chat/completions", bytes.NewReader(b))
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
		t.Fatal("a stalled request answered")
	}
	if !s.WaitAborts(2*time.Second, 1) {
		t.Fatal("stall did not see the client go away")
	}
	if s.WaitAborts(50*time.Millisecond, 2) {
		t.Fatal("aborts over-counted")
	}
	s.Reset()
	if s.Aborts() != 0 {
		t.Fatal("Reset kept aborts")
	}
}

func TestChatStreamEndsEarly(t *testing.T) {
	s := New()
	defer s.Close()
	body := map[string]any{"model": "m", "stream": true}

	s.Enqueue(Reply{Text: "half way", StreamError: "upstream blew up"})
	resp := post(t, s.URL+"/v1/chat/completions", nil, body)
	evs := readSSE(t, resp.Body)
	last := decode(t, evs[len(evs)-1].data)
	if dig(last, "error", "message") != "upstream blew up" || len(evs) != 4 {
		t.Fatalf("stream error events %v", evs)
	}

	s.Enqueue(Reply{Text: "half way", Truncate: true})
	resp = post(t, s.URL+"/v1/chat/completions", nil, body)
	data, err := io.ReadAll(resp.Body)
	if err != nil || strings.Contains(string(data), "[DONE]") || strings.Contains(string(data), "finish_reason\":\"stop") || !strings.Contains(string(data), "way") {
		t.Fatalf("truncated body %q err %v", data, err)
	}

	s.Enqueue(Reply{Text: "half way", Cut: true})
	resp = post(t, s.URL+"/v1/chat/completions", nil, body)
	data, err = io.ReadAll(resp.Body)
	if err == nil || !strings.Contains(string(data), "half") || strings.Contains(string(data), "[DONE]") {
		t.Fatalf("cut body %q err %v", data, err)
	}
}

func TestWaitForAndUnknownRoute(t *testing.T) {
	s := New()
	defer s.Close()
	go func() {
		time.Sleep(50 * time.Millisecond)
		http.Post(s.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"late"}`))
	}()
	r, ok := s.WaitFor(2*time.Second, func(r *Request) bool { return r.Model == "late" })
	if !ok || r.Kind != KindChat {
		t.Fatalf("WaitFor: %v %+v", ok, r)
	}
	if _, ok := s.WaitFor(50*time.Millisecond, func(r *Request) bool { return r.Model == "never" }); ok {
		t.Fatal("WaitFor matched nothing")
	}
	resp, err := http.Get(s.URL + "/nope")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatal(resp.StatusCode)
	}
}

func TestChunkSize(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Text: "héllo", ChunkSize: 2})
	resp := post(t, s.URL+"/v1/chat/completions", nil, map[string]any{"model": "m", "stream": true})
	var parts []string
	for _, e := range readSSE(t, resp.Body) {
		if e.data == "[DONE]" {
			continue
		}
		if c, ok := dig(decode(t, e.data), "choices", 0, "delta", "content").(string); ok && c != "" {
			parts = append(parts, c)
		}
	}
	if strings.Join(parts, "|") != "hé|ll|o" {
		t.Fatalf("%v", parts)
	}
}

func TestWaitHoldsNonStreamedAnswer(t *testing.T) {
	s := New()
	defer s.Close()
	s.Enqueue(Reply{Text: "late", Wait: 300 * time.Millisecond})
	start := time.Now()
	resp := post(t, s.URL+"/v1/chat/completions", nil, map[string]any{"model": "m"})
	resp.Body.Close()
	if d := time.Since(start); d < 300*time.Millisecond {
		t.Fatalf("answered after %v", d)
	}
}
