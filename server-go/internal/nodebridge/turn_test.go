package nodebridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeNode serves the turn endpoints like go-turn-bridge.ts would.
func fakeNode(t *testing.T, handle func(path string, body map[string]any) (int, any)) (*Client, *[]string) {
	t.Helper()
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method %s", r.Method)
		}
		if r.Header.Get(SecretHeader) != "s3cret" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		paths = append(paths, r.URL.Path)
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("%s: body is not a JSON object: %s", r.URL.Path, raw)
		}
		status, out := handle(r.URL.Path, body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	addr := strings.TrimPrefix(srv.URL, "http://")
	return New(func() string { return addr }, "s3cret"), &paths
}

func TestTurnRoundTrip(t *testing.T) {
	c, paths := fakeNode(t, func(path string, body map[string]any) (int, any) {
		switch path {
		case "/__alma_go/turn/prepare":
			if body["threadId"] != "t1" || body["model"] != "p1:gpt-x" {
				t.Errorf("prepare body %v", body)
			}
			if um, _ := body["userMessage"].(map[string]any); um["role"] != "user" {
				t.Errorf("userMessage %v", body["userMessage"])
			}
			return 200, map[string]any{
				"kind": "go", "turnId": "turn-1", "threadId": "t1", "savedUserMessageId": "u1",
				"messageStorageId": "t1--m1", "uiMessageId": "m1",
				"providerId": "p1", "modelId": "gpt-x",
				"provider":                map[string]any{"id": "p1", "type": "openai", "enabled": true, "hasCustomHeaders": false},
				"effectiveProviderType":   "openai",
				"initialActiveTools":      []string{"Echo"},
				"systemPrompt":            "be brief",
				"modelMessages":           []any{map[string]any{"role": "user", "content": "hi"}},
				"contextWindow":           128000,
				"generationRequestedAtMs": 1.7e12,
				"tools": []any{map[string]any{
					"name": "Echo", "type": "function", "description": "Echo",
					"inputSchema": map[string]any{"type": "object"},
				}},
			}
		case "/__alma_go/turn/tool":
			if body["turnId"] != "turn-1" || body["toolName"] != "Echo" || body["toolCallId"] != "c1" {
				t.Errorf("tool body %v", body)
			}
			if in, _ := body["input"].(map[string]any); in["text"] != "ab" {
				t.Errorf("tool input %v", body["input"])
			}
			return 200, map[string]any{"output": map[string]any{"echoed": "abab"}, "modelOutput": map[string]any{"type": "text", "value": "abab"}}
		case "/__alma_go/turn/finish":
			out, _ := body["outcome"].(map[string]any)
			if out["messageStorageId"] != "t1--m1" {
				t.Errorf("finish body %v", body)
			}
			if _, has := body["error"]; has {
				t.Errorf("finish sent both outcome and error")
			}
			return 200, map[string]any{"ok": true}
		}
		return 404, map[string]any{"error": "no route"}
	})
	ctx := context.Background()

	prep, err := c.TurnPrepare(ctx, TurnPrepareRequest{
		ThreadID: "t1", Model: "p1:gpt-x",
		UserMessage: &TurnUserMessage{Role: "user", Parts: json.RawMessage(`[{"type":"text","text":"hi"}]`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if prep.Kind != TurnKindGo || prep.TurnID != "turn-1" || prep.MessageStorageID != "t1--m1" || prep.Provider == nil || prep.Provider.Type != "openai" {
		t.Fatalf("prepare = %+v", prep)
	}
	if prep.InitialActiveTools == nil || len(*prep.InitialActiveTools) != 1 || len(prep.Tools) != 1 || prep.Tools[0].Name != "Echo" {
		t.Fatalf("tools = %+v / %v", prep.Tools, prep.InitialActiveTools)
	}
	if prep.ContextWindow == nil || *prep.ContextWindow != 128000 || prep.SavedUserMessageID == nil || *prep.SavedUserMessageID != "u1" {
		t.Fatalf("prepare scalars = %+v", prep)
	}

	res, err := c.TurnTool(ctx, TurnToolRequest{TurnID: prep.TurnID, ToolCallID: "c1", ToolName: "Echo", Input: json.RawMessage(`{"text":"ab"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Output) != `{"echoed":"abab"}` || res.Error != "" || res.Aborted {
		t.Fatalf("tool = %+v", res)
	}

	now := float64(time.Now().UnixMilli())
	fin, err := c.TurnFinish(ctx, TurnFinishRequest{TurnID: prep.TurnID, Outcome: &TurnOutcome{
		MessageStorageID: "t1--m1", UIMessageID: "m1", LastStreamAtMs: &now,
		ToolTimingTracker: TurnToolTiming{StartTimestamps: map[string]float64{"c1": now}, Durations: map[string]float64{"c1": 3}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !fin.OK || fin.Adopted || fin.Aborted {
		t.Fatalf("finish = %+v", fin)
	}
	want := []string{"/__alma_go/turn/prepare", "/__alma_go/turn/tool", "/__alma_go/turn/finish"}
	if strings.Join(*paths, ",") != strings.Join(want, ",") {
		t.Fatalf("paths = %v", *paths)
	}
}

func TestTurnPrepareKinds(t *testing.T) {
	answer := map[string]any{}
	c, _ := fakeNode(t, func(string, map[string]any) (int, any) { return 200, answer })
	ctx := context.Background()

	answer = map[string]any{"kind": "node", "reason": "acp-provider"}
	got, err := c.TurnPrepare(ctx, TurnPrepareRequest{ThreadID: "t", Model: "acp:x"})
	if err != nil || got.Kind != TurnKindNode || got.Reason != "acp-provider" || got.Adopted {
		t.Fatalf("node = %+v, %v", got, err)
	}
	answer = map[string]any{"kind": "node", "reason": "prepare-error", "adopted": true}
	if got, err = c.TurnPrepare(ctx, TurnPrepareRequest{ThreadID: "t", Model: "p:x"}); err != nil || !got.Adopted {
		t.Fatalf("adopted = %+v, %v", got, err)
	}
	answer = map[string]any{"kind": "done", "threadId": "t"}
	if got, err = c.TurnPrepare(ctx, TurnPrepareRequest{ThreadID: "t", Model: "p:img"}); err != nil || got.Kind != TurnKindDone {
		t.Fatalf("done = %+v, %v", got, err)
	}
	answer = map[string]any{"kind": "go"}
	if _, err = c.TurnPrepare(ctx, TurnPrepareRequest{ThreadID: "t", Model: "p:x"}); err == nil {
		t.Fatal("kind go without a turnId accepted")
	}
	answer = map[string]any{"kind": "weird"}
	if _, err = c.TurnPrepare(ctx, TurnPrepareRequest{ThreadID: "t", Model: "p:x"}); err == nil {
		t.Fatal("unknown kind accepted")
	}
}

func TestTurnToolAbortedAndErrors(t *testing.T) {
	c, _ := fakeNode(t, func(path string, body map[string]any) (int, any) {
		switch body["toolCallId"] {
		case "stopped":
			return 200, map[string]any{"aborted": true, "error": "Generation stopped"}
		case "bad":
			return 200, map[string]any{"error": "text: expected string", "errorKind": "invalid-input"}
		}
		if string(mustJSON(body["input"])) != "{}" {
			t.Errorf("empty input not sent as {}: %v", body["input"])
		}
		return 404, map[string]any{"error": "unknown turn"}
	})
	ctx := context.Background()
	res, err := c.TurnTool(ctx, TurnToolRequest{TurnID: "x", ToolCallID: "stopped", ToolName: "Bash"})
	if err != nil || !res.Aborted {
		t.Fatalf("aborted = %+v, %v", res, err)
	}
	res, err = c.TurnTool(ctx, TurnToolRequest{TurnID: "x", ToolCallID: "bad", ToolName: "Bash"})
	if err != nil || res.ErrorKind != ToolErrInvalidInput {
		t.Fatalf("invalid = %+v, %v", res, err)
	}
	_, err = c.TurnTool(ctx, TurnToolRequest{TurnID: "gone", ToolCallID: "c", ToolName: "Bash"})
	var he *TurnHTTPError
	if !errors.As(err, &he) || he.Status != 404 {
		t.Fatalf("unknown turn err = %v", err)
	}
}

func TestTurnFinishErrorAndValidation(t *testing.T) {
	c, _ := fakeNode(t, func(path string, body map[string]any) (int, any) {
		e, _ := body["error"].(map[string]any)
		if e["message"] != "LLM_EMPTY_STREAM" || e["statusCode"] != nil {
			t.Errorf("error body %v", body)
		}
		return 200, map[string]any{"ok": true, "adopted": true}
	})
	ctx := context.Background()
	if _, err := c.TurnFinish(ctx, TurnFinishRequest{TurnID: "x"}); err == nil {
		t.Fatal("finish without outcome or error accepted")
	}
	if _, err := c.TurnFinish(ctx, TurnFinishRequest{TurnID: "x", Outcome: &TurnOutcome{}, Error: &TurnError{Message: "m"}}); err == nil {
		t.Fatal("finish with both accepted")
	}
	got, err := c.TurnFinish(ctx, TurnFinishRequest{TurnID: "x", Error: &TurnError{Message: "LLM_EMPTY_STREAM"}})
	if err != nil || !got.OK || !got.Adopted {
		t.Fatalf("finish error = %+v, %v", got, err)
	}
}

func TestTurnSideEffects(t *testing.T) {
	c, paths := fakeNode(t, func(path string, body map[string]any) (int, any) {
		p, _ := body["payload"].(map[string]any)
		return 200, map[string]any{"ok": true, "send": p["type"] != "thread_updated"}
	})
	ctx := context.Background()
	got, err := c.TurnSideEffects(ctx, TurnSideEffectsRequest{ThreadID: "t", Payload: TurnBroadcast{Type: "thread_generating", Data: json.RawMessage(`{"id":"t","isGenerating":false}`)}})
	if err != nil || !got.Send {
		t.Fatalf("side effects = %+v, %v", got, err)
	}
	got, err = c.TurnSideEffects(ctx, TurnSideEffectsRequest{Payload: TurnBroadcast{Type: "thread_updated"}})
	if err != nil || got.Send {
		t.Fatalf("suppressed = %+v, %v", got, err)
	}
	if (*paths)[0] != "/__alma_go/turn/broadcast-side-effects" {
		t.Fatalf("paths = %v", *paths)
	}
}

func TestTurnSecretAndContext(t *testing.T) {
	c, _ := fakeNode(t, func(string, map[string]any) (int, any) { return 200, map[string]any{"ok": true} })
	c.Secret = "wrong"
	var he *TurnHTTPError
	if _, err := c.TurnSideEffects(context.Background(), TurnSideEffectsRequest{Payload: TurnBroadcast{Type: "x"}}); !errors.As(err, &he) || he.Status != 403 {
		t.Fatalf("wrong secret err = %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() {
		slow.CloseClientConnections()
		slow.Close()
	})
	sc := New(func() string { return strings.TrimPrefix(slow.URL, "http://") }, "s3cret")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := sc.TurnTool(ctx, TurnToolRequest{TurnID: "x", ToolCallID: "c", ToolName: "Bash"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled tool call err = %v", err)
	}

	none := New(func() string { return "" }, "s3cret")
	if _, err := none.TurnPrepare(context.Background(), TurnPrepareRequest{}); err == nil {
		t.Fatal("no Node server accepted")
	}
	for v, want := range map[string]bool{"": true, "1": true, "0": false} {
		t.Setenv("ALMA_GO_TURNS", v)
		if TurnsEnabled() != want {
			t.Fatalf("ALMA_GO_TURNS=%q: enabled %v", v, !want)
		}
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestResolveProxy(t *testing.T) {
	c, paths := fakeNode(t, func(path string, body map[string]any) (int, any) {
		switch body["url"] {
		case "https://api.example.com/v1/responses":
			return 200, map[string]any{"uri": "http://127.0.0.1:7890"}
		case "https://direct.example/":
			return 200, map[string]any{"uri": nil}
		}
		return 400, map[string]any{"error": "url is required"}
	})
	ctx := context.Background()
	if uri, err := c.ResolveProxy(ctx, "https://api.example.com/v1/responses"); err != nil || uri != "http://127.0.0.1:7890" {
		t.Fatalf("proxied = %q, %v", uri, err)
	}
	if uri, err := c.ResolveProxy(ctx, "https://direct.example/"); err != nil || uri != "" {
		t.Fatalf("direct = %q, %v", uri, err)
	}
	if _, err := c.ResolveProxy(ctx, ""); err == nil {
		t.Fatal("a 400 must be an error")
	}
	if (*paths)[0] != "/__alma_go/turn/resolve-proxy" {
		t.Fatalf("paths = %v", *paths)
	}
}

func TestFillBuiltinTools(t *testing.T) {
	tools := []TurnTool{{Name: "Edit", Builtin: "EditHashline", Native: &TurnNativeTool{Kind: "EditHashline"}}, {Name: "mcp_x", Type: "function", InputSchema: json.RawMessage(`{}`)}}
	if err := FillBuiltinTools(tools); err != nil {
		t.Fatal(err)
	}
	if tools[0].Builtin != "" || tools[0].Type != "function" || tools[0].Description == "" || !strings.Contains(string(tools[0].InputSchema), "\"properties\"") || tools[0].Native == nil {
		t.Fatalf("filled = %+v", tools[0])
	}
	if string(tools[1].InputSchema) != `{}` {
		t.Fatalf("non-builtin changed: %+v", tools[1])
	}
	if err := FillBuiltinTools([]TurnTool{{Name: "x", Builtin: "NoSuchTool"}}); err == nil {
		t.Fatal("unknown key: nil error")
	}
}
