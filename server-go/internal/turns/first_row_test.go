package turns

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestFirstRowWaits(t *testing.T) {
	for _, c := range []struct {
		name  string
		parts []ai.UIMessagePart
		want  bool
	}{
		{"none", nil, false},
		{"text opened", []ai.UIMessagePart{{Type: "step-start"}, {Type: "text", State: "streaming"}}, true},
		{"reasoning opened", []ai.UIMessagePart{{Type: "reasoning", State: "streaming"}}, true},
		{"text with a chunk", []ai.UIMessagePart{{Type: "text", Text: "Hel", State: "streaming"}}, false},
		{"empty text done", []ai.UIMessagePart{{Type: "text", State: "done"}}, false},
		{"tool input", []ai.UIMessagePart{{Type: "tool-Bash", State: "input-streaming"}}, false},
		{"text then step", []ai.UIMessagePart{{Type: "text", State: "streaming"}, {Type: "step-start"}}, false},
	} {
		if got := firstRowWaits(c.parts); got != c.want {
			t.Errorf("%s: firstRowWaits = %v, want %v", c.name, got, c.want)
		}
	}
}

// Node's first row carries the first text chunk (its stream reader queues
// the live message, which the delta has reached by the time it is read),
// so message_added and the FTS row index it; Go's matches.
func TestFirstRowCarriesFirstChunk(t *testing.T) {
	l := &llm{script: []func(http.ResponseWriter, http.Flusher){sse(
		chunk(`{"role":"assistant","content":"Hel"}`, ""),
		chunk(`{"content":"lo there"}`, ""),
		chunk(`{}`, "stop"),
		usageChunk,
	)}}
	b, th := newFakeBridge(), &fakeThreads{}
	_, fin := startTurn(t, l, b, th, nil)
	if fin.Error != nil {
		t.Fatalf("finish = %+v", fin)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.rows) == 0 || b.rows[0].Op != nodebridge.RowFirst {
		t.Fatalf("rows = %v", b.rows)
	}
	if first := string(b.rows[0].Message); !strings.Contains(first, `"text":"Hel"`) {
		t.Fatalf("first row = %s, want the first chunk", first)
	}
}

// TestAwaitFirstRow: a Task tool's events wait for the parent's assistant
// row (TestCtTaskEventPush's order: message_added assistant before
// subagent_message_added), and a turn without the gate does not wait.
func TestAwaitFirstRow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tr := &turn{ctx: ctx, p: &nodebridge.TurnPrepareResponse{}, firstRow: make(chan struct{})}
	done := make(chan struct{})
	go func() { tr.awaitFirstRow(context.Background()); close(done) }()
	select {
	case <-done:
		t.Fatal("awaitFirstRow returned before the row was written")
	case <-time.After(100 * time.Millisecond):
	}
	tr.firstRowDone()
	tr.firstRowDone() // the loop's end closes it again: no panic
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("awaitFirstRow still waiting after the row was written")
	}

	// The tool's own ctx ends the wait (a stopped turn).
	tr2 := &turn{ctx: ctx, p: &nodebridge.TurnPrepareResponse{}, firstRow: make(chan struct{})}
	tctx, tcancel := context.WithCancel(context.Background())
	tcancel()
	tr2.awaitFirstRow(tctx)

	// No gate (a subagent's own turn): no wait.
	(&turn{ctx: ctx}).awaitFirstRow(context.Background())
}
