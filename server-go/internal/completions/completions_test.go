package completions

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/openaicompat"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mockllm"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type fakeBridge struct {
	mu      sync.Mutex
	answer  *nodebridge.CompletionsPrepareResponse
	err     error
	bodies  []string
	persist int
}

func (b *fakeBridge) CompletionsPrepare(_ context.Context, body json.RawMessage) (*nodebridge.CompletionsPrepareResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bodies = append(b.bodies, string(body))
	return b.answer, b.err
}

func (b *fakeBridge) CompletionsPersistImage(context.Context, string, string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.persist++
	return "file:///x.png", nil
}

func goAnswer(stream bool) *nodebridge.CompletionsPrepareResponse {
	return &nodebridge.CompletionsPrepareResponse{Kind: "go", Stream: stream, ProviderID: "p", ModelID: "mock-1",
		Provider:      &nodebridge.TurnProvider{ID: "p", Type: "custom"},
		ModelMessages: json.RawMessage(`[{"role":"system","content":"sys"},{"role":"user","content":[{"type":"text","text":"hi"}]}]`)}
}

func setup(t *testing.T, b *fakeBridge) (*router.Registry, *mockllm.Server, *atomic.Int32) {
	t.Helper()
	llm := mockllm.New()
	t.Cleanup(llm.Close)
	built := &atomic.Int32{}
	s := &Service{Bridge: b, Now: func() time.Time { return time.UnixMilli(1700000000123) },
		Model: func(pid, mid string, prov *nodebridge.TurnProvider, persist func(string, string) string) (provider.LanguageModel, error) {
			built.Add(1)
			if pid != "p" || prov == nil || prov.Type != "custom" || persist == nil {
				t.Errorf("model(%q, %q, %+v)", pid, mid, prov)
			}
			if mid == "broken" {
				return nil, errors.New("no provider")
			}
			return openaicompat.New(openaicompat.Settings{Name: "p", BaseURL: llm.URL + "/v1", APIKey: "k"}).ChatModel(mid), nil
		}}
	reg := router.New("")
	Register(reg, s)
	return reg, llm, built
}

const reqBody = `{"model":"p:mock-1","messages":[{"role":"user","parts":[{"type":"text","text":"hi"}]}]}`

func TestStreamChunks(t *testing.T) {
	b := &fakeBridge{answer: goAnswer(true)}
	reg, llm, _ := setup(t, b)
	llm.SetDefault(mockllm.Reply{Text: "one two", ChunkSize: 4})
	w, err := routetest.Do(t, reg, "POST", "/api/chat/completions", reqBody)
	if err != nil {
		t.Fatal(err)
	}
	if b.bodies[0] != reqBody {
		t.Fatalf("prepare got %s", b.bodies[0])
	}
	h := w.Header()
	for k, v := range map[string]string{"Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-cache", "Connection": "keep-alive",
		"Access-Control-Allow-Origin": "*", "Access-Control-Allow-Headers": "Cache-Control", "X-Powered-By": "Express"} {
		if h.Get(k) != v {
			t.Errorf("header %s = %q", k, h.Get(k))
		}
	}
	want := `data: {"id":"chatcmpl-1700000000123","object":"chat.completion.chunk","created":1700000000,"model":"mock-1","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}

data: {"id":"chatcmpl-1700000000123","object":"chat.completion.chunk","created":1700000000,"model":"mock-1","choices":[{"index":0,"delta":{"content":"one "},"finish_reason":null}]}

data: {"id":"chatcmpl-1700000000123","object":"chat.completion.chunk","created":1700000000,"model":"mock-1","choices":[{"index":0,"delta":{"content":"two"},"finish_reason":null}]}

data: {"id":"chatcmpl-1700000000123","object":"chat.completion.chunk","created":1700000000,"model":"mock-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: [DONE]

`
	if w.Body.String() != want {
		t.Fatalf("body:\n%s", w.Body.String())
	}
	// The system message stays in the messages (allowSystemInMessages).
	reqs := llm.Requests()
	if len(reqs) != 1 || !strings.Contains(string(reqs[0].Body), `"role":"system"`) {
		t.Fatalf("upstream requests %d: %s", len(reqs), reqs[0].Body)
	}
}

func TestStreamUpstreamErrorEndsLikeNode(t *testing.T) {
	b := &fakeBridge{answer: goAnswer(true)}
	reg, llm, _ := setup(t, b)
	llm.SetDefault(mockllm.Reply{Status: 400, ErrorMessage: "refused"})
	w, err := routetest.Do(t, reg, "POST", "/api/chat/completions", reqBody)
	if err != nil {
		t.Fatal(err)
	}
	body := w.Body.String()
	if !strings.HasSuffix(body, `"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n") || strings.Contains(body, `"error"`) {
		t.Fatalf("body:\n%s", body)
	}
}

func TestNonStream(t *testing.T) {
	b := &fakeBridge{answer: goAnswer(false)}
	reg, llm, _ := setup(t, b)
	llm.SetDefault(mockllm.Reply{Text: "answer", Usage: &mockllm.Usage{Input: 3, Output: 1}})
	v := routetest.Obj(t, reg, "POST", "/api/chat/completions", reqBody, 200)
	want := `{"id":"chatcmpl-1700000000123","object":"chat.completion","created":1700000000,"model":"mock-1","choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`
	if got := string(mustMarshal(v)); got != want {
		t.Fatalf("got %s", got)
	}
	llm.SetDefault(mockllm.Reply{Status: 400, ErrorMessage: "refused"})
	e := routetest.Obj(t, reg, "POST", "/api/chat/completions", reqBody, 500)
	eo, _ := e.Get("error")
	if s := string(mustMarshal(eo)); !strings.Contains(s, `"type":"api_error","code":"completion_error"`) || !strings.Contains(s, "refused") {
		t.Fatalf("error %s", s)
	}
}

func mustMarshal(v any) []byte { return jsonx.Marshal(v) }

func TestDefers(t *testing.T) {
	cases := []struct {
		name   string
		bridge *fakeBridge
		ctype  string
		body   string
	}{
		{"node answer", &fakeBridge{answer: &nodebridge.CompletionsPrepareResponse{Kind: "node", Reason: "tools"}}, "application/json", reqBody},
		{"bridge error", &fakeBridge{err: errors.New("down")}, "application/json", reqBody},
		{"not json", &fakeBridge{answer: goAnswer(true)}, "text/plain", reqBody},
		{"invalid json", &fakeBridge{answer: goAnswer(true)}, "application/json", `{"model":`},
		{"array body", &fakeBridge{answer: goAnswer(true)}, "application/json", `[]`},
		{"bad messages", &fakeBridge{answer: &nodebridge.CompletionsPrepareResponse{Kind: "go", ProviderID: "p", ModelID: "mock-1",
			Provider: &nodebridge.TurnProvider{Type: "custom"}, ModelMessages: json.RawMessage(`{"x":1}`)}}, "application/json", reqBody},
		{"model error", &fakeBridge{answer: &nodebridge.CompletionsPrepareResponse{Kind: "go", ProviderID: "p", ModelID: "broken",
			Provider: &nodebridge.TurnProvider{Type: "custom"}, ModelMessages: json.RawMessage(`[]`)}}, "application/json", reqBody},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reg, llm, _ := setup(t, c.bridge)
			req := httptest.NewRequest("POST", "/api/chat/completions", strings.NewReader(c.body))
			req.Header.Set("Content-Type", c.ctype)
			body, over, _ := httpx.ReadBody(req, httpx.BodyLimit)
			w := httptest.NewRecorder()
			if err := reg.Lookup(req).Handler(w, req, body, over); !errors.Is(err, httpx.ErrDefer) {
				t.Fatalf("err = %v", err)
			}
			if w.Body.Len() != 0 || len(w.Header()) != 0 {
				t.Fatalf("wrote before deferring: %v %q", w.Header(), w.Body.String())
			}
			if len(llm.Requests()) != 0 {
				t.Fatal("deferred request reached the provider")
			}
		})
	}
}

// A client that goes away mid-stream does not abort the upstream call
// (Node's handler has no abort signal): the stream is read to its end.
func TestClientAbortKeepsUpstream(t *testing.T) {
	b := &fakeBridge{answer: goAnswer(true)}
	reg, llm, _ := setup(t, b)
	llm.SetDefault(mockllm.Reply{Text: "a b c d e f", ChunkSize: 2, Delay: 30 * time.Millisecond})
	handlerDone := make(chan time.Duration, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		body, over, _ := httpx.ReadBody(r, httpx.BodyLimit)
		_ = reg.Lookup(r).Handler(w, r, body, over)
		handlerDone <- time.Since(start)
	}))
	defer srv.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/api/chat/completions", strings.NewReader(reqBody))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			cancel()
			return
		}
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if strings.Contains(sc.Text(), `"content":"a "`) {
				break
			}
		}
		cancel()
		resp.Body.Close()
	}()
	<-done
	// The handler reads the upstream stream to its end (6 chunks, 30 ms
	// apart) although the client left after the first one; a cancelled
	// upstream would return at once.
	select {
	case d := <-handlerDone:
		if d < 150*time.Millisecond {
			t.Fatalf("handler returned after %v: the upstream call was cut", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("handler did not return")
	}
	if n := len(llm.Requests()); n != 1 {
		t.Fatalf("upstream requests %d", n)
	}
}

// Concurrent requests share no state (run with -race).
func TestConcurrent(t *testing.T) {
	b := &fakeBridge{answer: goAnswer(true)}
	reg, llm, built := setup(t, b)
	llm.SetDefault(mockllm.Reply{Text: "x y", ChunkSize: 1})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w, err := routetest.Do(t, reg, "POST", "/api/chat/completions", reqBody)
			if err != nil || !strings.HasSuffix(w.Body.String(), "data: [DONE]\n\n") {
				t.Errorf("err %v body %q", err, w.Body.String())
			}
		}()
	}
	wg.Wait()
	if built.Load() != 8 {
		t.Fatalf("models built %d", built.Load())
	}
}

// G23: an idle answer skips Node's prepare; ok=false asks it.
func TestIdlePrepare(t *testing.T) {
	b := &fakeBridge{answer: &nodebridge.CompletionsPrepareResponse{Kind: "node", Reason: "validation"}}
	llm := mockllm.New()
	t.Cleanup(llm.Close)
	llm.SetDefault(mockllm.Reply{Text: "idle"})
	idle := true
	s := &Service{Bridge: b, Now: func() time.Time { return time.UnixMilli(1700000000123) },
		IdlePrepare: func(_ context.Context, body []byte) (*nodebridge.CompletionsPrepareResponse, bool) {
			if string(body) != reqBody {
				t.Errorf("idle prepare got %s", body)
			}
			return goAnswer(false), idle
		},
		Model: func(pid, mid string, prov *nodebridge.TurnProvider, persist func(string, string) string) (provider.LanguageModel, error) {
			return openaicompat.New(openaicompat.Settings{Name: "p", BaseURL: llm.URL + "/v1", APIKey: "k"}).ChatModel(mid), nil
		}}
	reg := router.New("")
	Register(reg, s)
	v := routetest.Obj(t, reg, "POST", "/api/chat/completions", reqBody, 200)
	if got := string(mustMarshal(v)); !strings.Contains(got, `"content":"idle"`) || len(b.bodies) != 0 {
		t.Fatalf("idle: %s, Node asked %d times", got, len(b.bodies))
	}
	idle = false
	if _, err := routetest.Do(t, reg, "POST", "/api/chat/completions", reqBody); !errors.Is(err, httpx.ErrDefer) || len(b.bodies) != 1 {
		t.Fatalf("not idle: err %v, Node asked %d times", err, len(b.bodies))
	}
}
