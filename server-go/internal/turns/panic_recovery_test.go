package turns

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestTurnNilModelFinishesWithErrorInsteadOfPanic(t *testing.T) {
	b := newFakeBridge()
	th := &fakeThreads{}
	ended := make(chan string, 1)
	b.setup = func(r *Runner) {
		r.Model = func(*nodebridge.TurnPrepareResponse, providerutils.FetchFunc) (provider.LanguageModel, error) {
			return nil, nil
		}
		r.OnEnd = func(_, turnID string) { ended <- turnID }
	}
	r, fin := startTurn(t, &llm{script: []func(w http.ResponseWriter, f http.Flusher){sse()}}, b, th, nil)
	if fin.Error == nil || !strings.Contains(fin.Error.Message, "turn model is nil") {
		t.Fatalf("TurnFinish error = %+v, want turn model is nil", fin.Error)
	}
	select {
	case id := <-ended:
		if id != "turn1" {
			t.Fatalf("OnEnd turnID = %q, want turn1", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnEnd did not fire")
	}
	r.mu.Lock()
	_, stillTracked := r.turns["turn1"]
	r.mu.Unlock()
	if stillTracked {
		t.Fatal("turn1 was not cleaned up from Runner.turns")
	}
}

func TestTurnStreamPanicIsRecoveredAndFinalized(t *testing.T) {
	b := newFakeBridge()
	th := &fakeThreads{}
	ended := make(chan string, 1)
	b.setup = func(r *Runner) {
		r.Model = func(*nodebridge.TurnPrepareResponse, providerutils.FetchFunc) (provider.LanguageModel, error) {
			panic("simulated nil deref in turn")
		}
		r.OnEnd = func(_, turnID string) { ended <- turnID }
	}
	r, fin := startTurn(t, &llm{script: []func(w http.ResponseWriter, f http.Flusher){sse()}}, b, th, nil)
	if fin.Error == nil || !strings.Contains(fin.Error.Message, "simulated nil deref in turn") {
		t.Fatalf("TurnFinish error = %+v, want recovered panic message", fin.Error)
	}
	select {
	case id := <-ended:
		if id != "turn1" {
			t.Fatalf("OnEnd turnID = %q, want turn1", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnEnd did not fire after recovered panic")
	}
	r.mu.Lock()
	_, stillTracked := r.turns["turn1"]
	r.mu.Unlock()
	if stillTracked {
		t.Fatal("turn1 was not cleaned up after recovered panic")
	}
}

func TestSubagentNilModelEmitsFallbackWithoutPanic(t *testing.T) {
	r := &Runner{
		SubagentModel: func(*SubagentRequest) (provider.LanguageModel, error) {
			return nil, nil
		},
	}
	body, err := json.Marshal(SubagentRequest{
		RunID:      "run-nil-model",
		ThreadID:   "thread-1",
		ProviderID: "p1",
		ModelID:    "m1",
		Prompt:     "hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/subagent", strings.NewReader(string(body)))
	w := httptest.NewRecorder()
	r.ServeSubagent(w, req)
	if !strings.Contains(w.Body.String(), `"type":"fallback"`) || !strings.Contains(w.Body.String(), "subagent model is nil") {
		t.Fatalf("ServeSubagent body = %q, want fallback with subagent model is nil", w.Body.String())
	}
}
