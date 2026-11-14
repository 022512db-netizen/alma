package turns

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// Ported from electron/deepseek-language-model.test.ts.

var errDSCaptured = errors.New("request captured")

func dsCapture(t *testing.T, modelID string, opts provider.CallOptions) (string, map[string]any) {
	t.Helper()
	key := "test"
	var url string
	var body map[string]any
	fetch := func(r *http.Request) (*http.Response, error) {
		url = r.URL.String()
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &body); err != nil {
			t.Fatalf("body: %v", err)
		}
		return nil, errDSCaptured
	}
	m, err := typedModel(typedProvider{Type: "deepseek", APIKey: &key}, modelID, fetch, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.DoGenerate(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "request captured") {
		t.Fatalf("err = %v", err)
	}
	return url, body
}

func dsUser(text string) provider.Message {
	return provider.Message{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: text}}}
}

func TestDeepSeekResponsesReadImage(t *testing.T) {
	url, body := dsCapture(t, "deepseek-flash", provider.CallOptions{Prompt: provider.Prompt{
		dsUser("Read the image."),
		{Role: provider.RoleAssistant, Content: []provider.Part{{Type: provider.PartToolCall, ToolCallID: "read-1", ToolName: "Read", Input: map[string]any{"file_path": "image.png"}}}},
		{Role: provider.RoleTool, Content: []provider.Part{{Type: provider.PartToolResult, ToolCallID: "read-1", ToolName: "Read", Output: &provider.ToolResultOutput{
			Type: "content", Content: []provider.ToolResultContent{
				{Type: "text", Text: "Image image.png"},
				{Type: "file", Data: provider.FileData{Type: "data", Data: "QUJDRA=="}, MediaType: "image/png"},
			}}}}},
	}})
	if url != "https://api.deepseek.com/responses" {
		t.Fatalf("url = %s", url)
	}
	if body["store"] != false {
		t.Fatalf("store = %v", body["store"])
	}
	want := map[string]any{"type": "function_call_output", "call_id": "read-1", "output": []any{
		map[string]any{"type": "input_text", "text": "Image image.png"},
		map[string]any{"type": "input_image", "image_url": "data:image/png;base64,QUJDRA=="},
	}}
	for _, it := range body["input"].([]any) {
		if reflect.DeepEqual(it, want) {
			return
		}
	}
	t.Fatalf("input lacks the function_call_output image: %v", body["input"])
}

func TestDeepSeekResponsesModels(t *testing.T) {
	for _, id := range []string{"deepseek-flash", "deepseek-v4-pro", "deepseek-v4-flash", "deepseek-v4-flash-vision-exp"} {
		if url, _ := dsCapture(t, id, provider.CallOptions{Prompt: provider.Prompt{dsUser("Hello.")}}); url != "https://api.deepseek.com/responses" {
			t.Fatalf("%s: url = %s", id, url)
		}
	}
	for _, id := range []string{"deepseek-chat", "deepseek-reasoner", "third-party-deepseek-model"} {
		if supportsDeepSeekResponsesAPI(id) {
			t.Fatalf("%s must stay on chat", id)
		}
	}
}

func TestDeepSeekResponsesForcesStateless(t *testing.T) {
	_, body := dsCapture(t, "deepseek-v4-pro", provider.CallOptions{
		Prompt:          provider.Prompt{dsUser("Hello.")},
		ProviderOptions: provider.ProviderOptions{"openai": jsjson.Obj("store", true)},
	})
	if body["store"] != false {
		t.Fatalf("store = %v", body["store"])
	}
}

func TestDeepSeekResponsesReasoningEffort(t *testing.T) {
	capture := func(model string, ds *jsjson.Object) map[string]any {
		temp := 0.7
		opts := provider.CallOptions{
			Prompt:      provider.Prompt{{Role: provider.RoleSystem, System: "Be brief."}, dsUser("Hello.")},
			Temperature: &temp,
		}
		if ds != nil {
			opts.ProviderOptions = provider.ProviderOptions{"deepseek": ds}
		}
		_, body := dsCapture(t, model, opts)
		return body
	}
	// buildDeepSeekProviderOptions('max') / ('off').
	body := capture("deepseek-v4-pro", jsjson.Obj("thinking", jsjson.Obj("type", "enabled"), "reasoningEffort", "max"))
	if !reflect.DeepEqual(body["reasoning"], map[string]any{"effort": "max"}) {
		t.Fatalf("reasoning = %v", body["reasoning"])
	}
	if role := body["input"].([]any)[0].(map[string]any)["role"]; role != "system" {
		t.Fatalf("system role = %v", role)
	}
	if body["store"] != false {
		t.Fatalf("store = %v", body["store"])
	}
	body = capture("deepseek-v4-flash", jsjson.Obj("thinking", jsjson.Obj("type", "disabled")))
	if !reflect.DeepEqual(body["reasoning"], map[string]any{"effort": "none"}) {
		t.Fatalf("off: reasoning = %v", body["reasoning"])
	}
	body = capture("deepseek-v4-pro", nil)
	if _, ok := body["reasoning"]; ok {
		t.Fatalf("no effort: reasoning = %v", body["reasoning"])
	}
	for in, want := range map[string]string{"off": "none", "none": "none", "minimal": "low", "low": "low", "medium": "high", "high": "high", "xhigh": "high", "max": "max", "ultra": "max", "": "", "bogus": ""} {
		if got := mapDeepSeekReasoningEffort(in); got != want {
			t.Fatalf("map(%q) = %q, want %q", in, got, want)
		}
	}
}

const dsReasoningID = "84c2a47e-5b9f-4542-ab77-8b87252b9a2b"
const dsMessageID = "d8a2ddda-5a4d-489e-8ddf-df87bfb66556"

var dsSSEEvents = []string{
	`{"type":"response.created","response":{"id":"resp-1","created_at":1789479000,"model":"deepseek-flash","object":"response","output":[],"status":"in_progress"}}`,
	`{"type":"response.output_item.added","item":{"type":"reasoning","id":"` + dsReasoningID + `","status":"in_progress","content":[],"summary":[],"encrypted_content":"enc-0"},"output_index":0,"sequence_number":2}`,
	`{"type":"response.content_part.added","content_index":0,"item_id":"` + dsReasoningID + `","output_index":0,"part":{"type":"reasoning_text","text":""},"sequence_number":3}`,
	`{"type":"response.reasoning_text.delta","content_index":0,"delta":"We need","item_id":"` + dsReasoningID + `","output_index":0,"sequence_number":4}`,
	`{"type":"response.reasoning_text.delta","content_index":0,"delta":" answer briefly.","item_id":"` + dsReasoningID + `","output_index":0,"sequence_number":5}`,
	`{"type":"response.reasoning_text.done","content_index":0,"item_id":"` + dsReasoningID + `","output_index":0,"sequence_number":6,"text":"We need answer briefly."}`,
	`{"type":"response.output_item.done","item":{"type":"reasoning","id":"` + dsReasoningID + `","status":"completed","content":[{"type":"reasoning_text","text":"We need answer briefly."}],"summary":[],"encrypted_content":"enc-0"},"output_index":0,"sequence_number":7}`,
	`{"type":"response.output_item.added","item":{"type":"message","id":"` + dsMessageID + `","status":"in_progress","content":[],"role":"assistant"},"output_index":1,"sequence_number":8}`,
	`{"type":"response.output_text.delta","content_index":0,"delta":"2","item_id":"` + dsMessageID + `","output_index":1,"sequence_number":9}`,
	`{"type":"response.output_item.done","item":{"type":"message","id":"` + dsMessageID + `","status":"completed","content":[{"type":"output_text","annotations":[],"text":"2"}],"role":"assistant"},"output_index":1,"sequence_number":10}`,
	`{"type":"response.completed","response":{"id":"resp-1","created_at":1789479000,"model":"deepseek-flash","object":"response","status":"completed","output":[],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}},"sequence_number":11}`,
}

func dsModelServing(t *testing.T, contentType, body string) provider.LanguageModel {
	t.Helper()
	key := "test"
	fetch := func(r *http.Request) (*http.Response, error) {
		h := http.Header{}
		h.Set("Content-Type", contentType)
		h.Set("Content-Length", "1")
		return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	m, err := typedModel(typedProvider{Type: "deepseek", APIKey: &key}, "deepseek-flash", fetch, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestDeepSeekResponsesStreamsReasoning(t *testing.T) {
	var sse strings.Builder
	for i, ev := range dsSSEEvents {
		var head struct{ Type string }
		_ = json.Unmarshal([]byte(ev), &head)
		nl := "\n"
		if i%2 == 1 {
			nl = "\r\n" // a trailing \r is dropped
		}
		sse.WriteString("event: " + head.Type + nl + "data: " + ev + nl + nl)
	}
	m := dsModelServing(t, "text/event-stream", sse.String())
	res, err := m.DoStream(context.Background(), provider.CallOptions{Prompt: provider.Prompt{dsUser("1+1=?")}})
	if err != nil {
		t.Fatal(err)
	}
	var reasoning, text strings.Builder
	var started, ended bool
	for p := range res.Stream {
		switch p.Type {
		case provider.StreamReasoningDelta:
			reasoning.WriteString(p.Delta)
		case provider.StreamReasoningStart:
			started = started || p.ID == dsReasoningID+":0"
		case provider.StreamReasoningEnd:
			ended = ended || p.ID == dsReasoningID+":0"
		case provider.StreamTextDelta:
			text.WriteString(p.Delta)
		case "error":
			t.Fatalf("error part: %+v", p)
		}
	}
	if reasoning.String() != "We need answer briefly." || !started || !ended || text.String() != "2" {
		t.Fatalf("reasoning=%q started=%v ended=%v text=%q", reasoning.String(), started, ended, text.String())
	}
}

func TestDeepSeekResponsesGenerateReasoning(t *testing.T) {
	body := `{"id":"resp-1","object":"response","created_at":1789479000,"model":"deepseek-flash","status":"completed","output":[` +
		`{"type":"reasoning","id":"` + dsReasoningID + `","status":"completed","content":[{"type":"reasoning_text","text":"We need answer briefly."}],"summary":[],"encrypted_content":"enc-0"},` +
		`{"type":"message","id":"` + dsMessageID + `","status":"completed","content":[{"type":"output_text","annotations":[],"text":"2"}],"role":"assistant"}],` +
		`"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`
	m := dsModelServing(t, "application/json", body)
	res, err := m.DoGenerate(context.Background(), provider.CallOptions{Prompt: provider.Prompt{dsUser("1+1=?")}})
	if err != nil {
		t.Fatal(err)
	}
	var gotReasoning, gotText bool
	for _, c := range res.Content {
		gotReasoning = gotReasoning || (c.Type == "reasoning" && c.Text == "We need answer briefly.")
		gotText = gotText || (c.Type == "text" && c.Text == "2")
	}
	if !gotReasoning || !gotText {
		t.Fatalf("content = %+v", res.Content)
	}
}

func TestDeepSeekResponsesUntouchedShapes(t *testing.T) {
	chunk := jsjson.Obj("type", "response.reasoning_summary_text.delta", "item_id", "r1", "summary_index", 0.0, "delta", "x")
	if translateDeepSeekResponsesChunk(chunk) != any(chunk) {
		t.Fatal("an OpenAI-shaped chunk must come back as is")
	}
	errBody := jsjson.Obj("error", jsjson.Obj("message", "nope"))
	if translateDeepSeekResponsesBody(errBody) != any(errBody) {
		t.Fatal("an error body must come back as is")
	}
	in := `{"output":[{"type":"reasoning","id":"r1","content":[{"type":"reasoning_text","text":"t"}],"summary":[{"type":"summary_text","text":"already"}]}]}`
	v, _ := jsjson.DecodeString(in)
	if got := jsjson.MarshalString(translateDeepSeekResponsesBody(v)); got != in {
		t.Fatalf("got %s", got)
	}
	// A data line that is not a chunk object stays byte-identical.
	for _, l := range []string{"data: [DONE]", "data: {bad", `data: {"type":"response.output_text.delta","delta":"x"}`, ": ping"} {
		if got := translateDeepSeekSseLine(l); got != l {
			t.Fatalf("%q -> %q", l, got)
		}
	}
	if got := translateDeepSeekSseLine(`data: {"type":"response.reasoning_text.delta","delta":"a"}`); got != `data: {"type":"response.reasoning_summary_text.delta","delta":"a","summary_index":0}` {
		t.Fatalf("delta line = %s", got)
	}
}

func TestReorderDeepSeekResponsesInput(t *testing.T) {
	dec := func(s string) []any {
		v, err := jsjson.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return v.([]any)
	}
	const (
		user = `{"role":"user","content":"add"}`
		text = `{"role":"assistant","content":[{"type":"output_text","text":"hmm"}]}`
	)
	call := func(id string) string {
		return `{"type":"function_call","call_id":"` + id + `","name":"add","arguments":"{}"}`
	}
	out := func(id string) string { return `{"type":"function_call_output","call_id":"` + id + `","output":"5"}` }
	join := func(xs ...string) string { return "[" + strings.Join(xs, ",") + "]" }

	got, moved := reorderDeepSeekResponsesInput(dec(join(user, call("a"), call("b"), text, out("a"), out("b"), user)))
	if !moved || jsjson.MarshalString(got) != join(user, text, call("a"), call("b"), out("a"), out("b"), user) {
		t.Fatalf("moved=%v got %s", moved, jsjson.MarshalString(got))
	}
	in := dec(join(user, text, call("a"), out("a"), text, user))
	if got, moved := reorderDeepSeekResponsesInput(in); moved || &got[0] != &in[0] {
		t.Fatal("a well-ordered input must come back as is")
	}

	// The request body is rewritten only when an item moved.
	body := []byte(`{"model":"deepseek-flash","input":` + join(user, call("a"), text, out("a")) + `,"store":false}`)
	next, ok := reorderDeepSeekRequestBody(body)
	if !ok || string(next) != `{"model":"deepseek-flash","input":`+join(user, text, call("a"), out("a"))+`,"store":false}` {
		t.Fatalf("ok=%v body %s", ok, next)
	}
	same := []byte(`{"input":` + join(user, text) + `}`)
	if _, ok := reorderDeepSeekRequestBody(same); ok {
		t.Fatal("an ordered body must not be rewritten")
	}
}

func TestDeepSeekResponsesFetchRewritesBody(t *testing.T) {
	var sent string
	var cl int64
	base := func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		sent, cl = string(b), r.ContentLength
		return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{}}`))}, nil
	}
	body := `{"input":[{"type":"function_call","call_id":"a"},{"role":"assistant","content":"x"},{"type":"function_call_output","call_id":"a"}]}`
	req, _ := http.NewRequest("POST", "https://api.deepseek.com/responses", strings.NewReader(body))
	resp, err := deepSeekResponsesFetch(base)(req)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"input":[{"role":"assistant","content":"x"},{"type":"function_call","call_id":"a"},{"type":"function_call_output","call_id":"a"}]}`
	if sent != want || cl != int64(len(want)) {
		t.Fatalf("sent %s (%d)", sent, cl)
	}
	// A non-2xx response is passed through untranslated.
	if b, _ := io.ReadAll(resp.Body); string(b) != `{"error":{}}` {
		t.Fatalf("error body %s", b)
	}
}
