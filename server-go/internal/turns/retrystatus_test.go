package turns

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestHTTP499ClassifyRetryAndFatal(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	e499 := &nodebridge.TurnError{Message: "Client Closed Request", StatusCode: 499}
	if got := fatalProviderError(e499); got != "" {
		t.Fatalf("HTTP 499 must not be fatal client error, got %q", got)
	}
	if !isRetryableTurnError(e499) {
		t.Fatalf("HTTP 499 should be retryable")
	}
	if b := classifyRetry(e499, now); b.Kind != nodebridge.RetryRetryable {
		t.Fatalf("classifyRetry(499) = %+v", b)
	}
	// Wrapped inside a RetryError's LastError.
	wrapped := &nodebridge.TurnError{
		Name:      "AI_RetryError",
		Message:   "Failed after 3 attempts. Last error: AI_APICallError: Client Closed Request",
		LastError: e499,
	}
	if !isRetryableTurnError(wrapped) {
		t.Fatalf("RetryError wrapping 499 should be retryable")
	}
	// Text-only HTTP 499 should also be recognized, while arbitrary numbers like "499 tokens" must not.
	if !isRetryableTurnError(&nodebridge.TurnError{Message: "HTTP 499 Client Closed Request"}) {
		t.Fatalf("HTTP 499 message should be retryable")
	}
	if isRetryableTurnError(&nodebridge.TurnError{Message: "bad prompt with 499 tokens", StatusCode: 400}) {
		t.Fatalf("400 with 499 tokens must not be retryable")
	}
}

func TestRetryStatusSanitizationAndExtraction(t *testing.T) {
	// Redacts bearer tokens, api keys, and sk- secrets; strips wrapper prefixes; collapses HTML.
	raw := "AI_RetryError: Failed after 3 attempts. Last error: AI_APICallError: upstream failed Bearer eyJhbGciOiJIUzI1NiJ9.payload key=sk-secret123456789012"
	clean := sanitizeRetryMessage(raw)
	if strings.Contains(clean, "eyJhbGciOiJIUzI1NiJ9") || strings.Contains(clean, "sk-secret123456789012") {
		t.Fatalf("secret leaked: %q", clean)
	}
	if strings.Contains(clean, "Failed after 3 attempts") || strings.Contains(clean, "AI_APICallError") {
		t.Fatalf("wrapper not stripped: %q", clean)
	}

	htmlErr := "<!DOCTYPE html><html><head><title>502 Bad Gateway</title></head><body><h1>502 Bad Gateway</h1></body></html>"
	if got := sanitizeRetryMessage(htmlErr); got != "502 Bad Gateway" {
		t.Fatalf("html sanitize = %q, want 502 Bad Gateway", got)
	}

	// Extracts statusCode and provider JSON error message from APICallError.
	apiErr := provider.NewAPICallError(provider.APICallError{
		Message:      "Internal Server Error",
		StatusCode:   500,
		ResponseBody: `{"error":{"message":"upstream gateway overloaded","type":"server_error"}}`,
	}, nil)
	code, msg := retryErrorInfo(apiErr)
	if code != 500 || msg != "upstream gateway overloaded" {
		t.Fatalf("retryErrorInfo = (%d, %q)", code, msg)
	}

	// Extracts nested LastError statusCode from TurnError (RetryError wrapper).
	te := &nodebridge.TurnError{
		Name:    "AI_RetryError",
		Message: "Failed after 3 attempts. Last error: AI_APICallError: Client Closed Request",
		LastError: &nodebridge.TurnError{
			Name:         "AI_APICallError",
			Message:      "Client Closed Request",
			StatusCode:   499,
			ResponseBody: `{"error":{"message":"upstream aborted request"}}`,
		},
	}
	code, msg = retryTurnErrorInfo(te, nodebridge.RetryRetryable, "")
	if code != 499 || msg != "upstream aborted request" {
		t.Fatalf("retryTurnErrorInfo = (%d, %q)", code, msg)
	}

	// Empty stream & inactivity timeout sentinels.
	code, msg = retryTurnErrorInfo(&nodebridge.TurnError{Message: "LLM_EMPTY_STREAM"}, nodebridge.RetryEmpty, "")
	if code != 0 || msg != "Empty response" {
		t.Fatalf("empty stream = (%d, %q)", code, msg)
	}
	ms := 60000.0
	code, msg = retryTurnErrorInfo(&nodebridge.TurnError{Name: "StreamInactivityTimeoutError", Message: "STREAM_INACTIVITY_TIMEOUT", ThresholdMs: &ms}, nodebridge.RetryRetryable, "")
	if code != 0 || !strings.Contains(msg, "Stream timed out") || !strings.Contains(msg, "60s") {
		t.Fatalf("timeout = (%d, %q)", code, msg)
	}
}

func TestLocalRetryEmitsStatusBeforeBackoff(t *testing.T) {
	rig := localRetryTurn(t)
	te := &nodebridge.TurnError{
		Name:         "AI_APICallError",
		Message:      "Internal Server Error",
		StatusCode:   500,
		ResponseBody: `{"error":{"message":"backend busy"}}`,
	}
	rig.finish(te)
	if rig.tr.localRetry == nil {
		t.Fatal("expected localRetry plan")
	}
	// Shorten wait so test completes immediately while still asserting broadcast-before-wait.
	rig.tr.localRetry.wait = 15 * time.Millisecond
	rig.next = func(nodebridge.TurnRetryState) (*nodebridge.TurnPrepareResponse, string) {
		return nil, "stop test"
	}
	rig.tr.r.EndGen = func(threadID, turnID string) bool { _, ok := rig.gen.EndGoTurn(threadID, turnID); return ok }
	if _, err := rig.tr.r.DB().Exec(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, is_generating INTEGER, updated_at TEXT); INSERT INTO chat_threads VALUES ('th', 1, '')`); err != nil {
		t.Fatal(err)
	}
	rig.tr.r.continueLocal(rig.tr)

	var retryPayload map[string]any
	for _, s := range rig.th.sent {
		if s.typ == "generation_retry" {
			if err := json.Unmarshal([]byte(s.data), &retryPayload); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if retryPayload == nil {
		t.Fatalf("expected generation_retry broadcast, got %v", rig.th.types())
	}
	if retryPayload["threadId"] != "th" || retryPayload["statusCode"] != float64(500) ||
		retryPayload["attempt"] != float64(2) || retryPayload["maxAttempts"] != float64(retryMax) ||
		retryPayload["message"] != "backend busy" || retryPayload["layer"] != retryLayerTurn {
		t.Fatalf("unexpected retry payload: %+v", retryPayload)
	}
	if ms, _ := retryPayload["retryInMs"].(float64); ms <= 0 {
		t.Fatalf("expected positive retryInMs, got %+v", retryPayload)
	}
}

func TestRunRetryEmitsStatusBeforeBackoff(t *testing.T) {
	old := emptyRetryDelay
	emptyRetryDelay = 5 * time.Millisecond
	defer func() { emptyRetryDelay = old }()

	th := &recThreads{}
	b := &retryBridge{}
	r := &Runner{Bridge: b, Threads: th}
	gerr := &nodebridge.TurnError{Name: "AI_APICallError", Message: "Client Closed Request", StatusCode: 499}
	r.runRetry(&nodebridge.TurnPrepareResponse{ThreadID: "t1"}, nodebridge.TurnRetryState{},
		&nodebridge.TurnFinishResponse{Retry: nodebridge.RetryEmpty, RetryID: "r1"}, false, nil, false)
	if !strings.Contains(th.types(), "generation_retry") {
		t.Fatalf("expected generation_retry for empty retry, got %s", th.types())
	}
	if !strings.Contains(th.sent[0].data, `"attempt":2`) || !strings.Contains(th.sent[0].data, `"maxAttempts":3`) || !strings.Contains(th.sent[0].data, `"Empty response"`) {
		t.Fatalf("unexpected empty retry payload: %s", th.sent[0].data)
	}

	th2 := &recThreads{}
	r2 := &Runner{Bridge: &retryBridge{}, Threads: th2}
	// Retryable 499 — use a quick retry by verifying broadcast before reset/wait:
	// start in goroutine and inspect that generation_retry arrives immediately (<200ms),
	// well before the 1s backoff finishes.
	done := make(chan struct{})
	go func() {
		r2.runRetry(&nodebridge.TurnPrepareResponse{ThreadID: "t2"}, nodebridge.TurnRetryState{},
			&nodebridge.TurnFinishResponse{Retry: nodebridge.RetryRetryable, RetryID: "r2", ErrorType: "retryable error (499)"}, false, gerr, false)
		close(done)
	}()
	deadline := time.Now().Add(400 * time.Millisecond)
	var got string
	for time.Now().Before(deadline) {
		th2.mu.Lock()
		if len(th2.sent) > 0 {
			got = th2.sent[0].data
		}
		th2.mu.Unlock()
		if got != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got == "" {
		t.Fatal("generation_retry was not emitted before the 1s backoff wait")
	}
	if !strings.Contains(got, `"statusCode":499`) || !strings.Contains(got, `"attempt":2`) || !strings.Contains(got, `"maxAttempts":6`) {
		t.Fatalf("unexpected 499 retry payload: %s", got)
	}
	<-done
}

type flakyStreamModel struct {
	mu       sync.Mutex
	attempts int
	errs     []error
}

func (m *flakyStreamModel) Provider() string { return "test" }
func (m *flakyStreamModel) ModelID() string  { return "flaky" }
func (m *flakyStreamModel) SupportedURLs(context.Context) map[string][]*regexp.Regexp {
	return nil
}
func (m *flakyStreamModel) DoGenerate(context.Context, provider.CallOptions) (*provider.GenerateResult, error) {
	return nil, errors.New("unused")
}
func (m *flakyStreamModel) DoStream(context.Context, provider.CallOptions) (*provider.StreamResult, error) {
	m.mu.Lock()
	i := m.attempts
	m.attempts++
	m.mu.Unlock()
	if i < len(m.errs) {
		return nil, m.errs[i]
	}
	seq := iter.Seq[provider.StreamPart](func(yield func(provider.StreamPart) bool) {
		parts := []provider.StreamPart{
			{Type: "stream-start"},
			{Type: "text-start", ID: "0"},
			{Type: "text-delta", ID: "0", Delta: "recovered!"},
			{Type: "text-end", ID: "0"},
			{Type: "finish", FinishReason: &provider.FinishReason{Unified: "stop"}},
		}
		for _, p := range parts {
			if !yield(p) {
				return
			}
		}
	})
	return &provider.StreamResult{Stream: seq}, nil
}

func TestInnerStreamTextRetryEmitsAndClearsOnOutput(t *testing.T) {
	th := &recThreads{}
	r := &Runner{Threads: th}
	tr := &turn{
		r: r,
		p: &nodebridge.TurnPrepareResponse{ThreadID: "t-inner", TurnID: "tu-inner"},
	}
	model := &flakyStreamModel{
		errs: []error{
			provider.NewAPICallError(provider.APICallError{Message: "Client Closed Request", StatusCode: 499}, nil),
			provider.NewAPICallError(provider.APICallError{Message: "Internal Server Error", StatusCode: 500, ResponseBody: `{"error":{"message":"upstream unavailable"}}`}, nil),
		},
	}

	prompt := "hello"
	res := ai.StreamText(context.Background(), ai.StreamTextOptions{
		Model:         model,
		PromptOptions: ai.PromptOptions{Prompt: &prompt},
		OnRetry: func(ev ai.RetryEvent) {
			code, msg := retryErrorInfo(ev.Error)
			if code == 0 {
				code = ev.StatusCode
			}
			tr.retryShown.Store(true)
			tr.r.broadcastRetryStatus(tr.p.ThreadID, retryStatusPayload(
				tr.p.ThreadID, ev.Attempt, ev.MaxAttempts, code, msg, ev.Delay.Milliseconds(), time.Now(), retryLayerRequest,
			))
		},
		OnChunk: func(p ai.StreamPart) {
			if isRetryClearingChunk(p) {
				tr.clearRetryStatus()
			}
		},
		Internal: ai.Internal{
			RetrySleep: func(context.Context, time.Duration) error { return nil },
		},
	})
	txt, err := res.Text()
	if err != nil || txt != "recovered!" {
		t.Fatalf("StreamText got (%q, %v), want (recovered!, nil)", txt, err)
	}
	if len(th.sent) != 3 {
		t.Fatalf("expected 3 generation_retry broadcasts (499, 500, clear), got %d: %+v", len(th.sent), th.sent)
	}
	if !strings.Contains(th.sent[0].data, `"statusCode":499`) || !strings.Contains(th.sent[0].data, `"attempt":2`) || !strings.Contains(th.sent[0].data, `"maxAttempts":3`) {
		t.Fatalf("sent[0] = %s", th.sent[0].data)
	}
	if !strings.Contains(th.sent[1].data, `"statusCode":500`) || !strings.Contains(th.sent[1].data, `"upstream unavailable"`) || !strings.Contains(th.sent[1].data, `"attempt":3`) {
		t.Fatalf("sent[1] = %s", th.sent[1].data)
	}
	if !strings.Contains(th.sent[2].data, `"clear":true`) || !strings.Contains(th.sent[2].data, `"threadId":"t-inner"`) {
		t.Fatalf("sent[2] = %s", th.sent[2].data)
	}
}
