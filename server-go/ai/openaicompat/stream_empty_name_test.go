package openaicompat

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

func TestDoStreamEmptyInitialToolNameAndMissingID(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"c1","created":1700000000,"model":"qwen3-coder","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"","type":"function","function":{"name":"","arguments":""}}]},"finish_reason":null}]}`,
		`data: {"id":"c1","created":1700000000,"model":"qwen3-coder","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"Bash","arguments":"{\"command\":"}}]},"finish_reason":null}]}`,
		`data: {"id":"c1","created":1700000000,"model":"qwen3-coder","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"pwd\"}"}}]},"finish_reason":null}]}`,
		`data: {"id":"c1","created":1700000000,"model":"qwen3-coder","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: [DONE]`,
		``,
	}, "\n\n")

	m := New(Settings{
		Name:    "qwen",
		BaseURL: "https://example.test/v1",
		APIKey:  "k",
		Fetch: func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(sse)),
			}, nil
		},
	}).ChatModel("qwen3-coder")

	res, err := m.DoStream(context.Background(), provider.CallOptions{
		Prompt: provider.Prompt{{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var calls []provider.StreamPart
	for p := range res.Stream {
		if p.Type == provider.StreamError {
			t.Fatalf("unexpected stream error: %v", p.Error)
		}
		if p.Type == provider.StreamToolCall {
			calls = append(calls, p)
		}
	}
	if len(calls) != 1 || calls[0].ToolName != "Bash" || calls[0].Input != `{"command":"pwd"}` || calls[0].ToolCallID == "" {
		t.Fatalf("got calls %+v", calls)
	}
}
