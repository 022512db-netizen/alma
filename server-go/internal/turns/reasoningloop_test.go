package turns

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
)

func TestReasoningLooping(t *testing.T) {
	passage := "Okay, so the user wants the summary table. I should list each file with its size and then sort by date. Let me write the table now and double-check the columns.\n\n"
	varied := func(n int) string {
		var b strings.Builder
		for i := 0; b.Len() < n; i++ {
			fmt.Fprintf(&b, "Step %d: check the %d-th branch of the parser; the case at line %d reads token %d.\n", i, i*7%13, 40+i*3, i*i%97)
		}
		return b.String()
	}
	for _, c := range []struct {
		name string
		text string
		want bool
	}{
		{"paragraph loop", varied(3000) + strings.Repeat(passage, 30), true},
		{"short phrase loop", varied(500) + strings.Repeat("I will now proceed. ", 300), true},
		{"single character run", "Thinking" + strings.Repeat("=", 5000), true},
		{"varied thinking", varied(40000), false},
		{"too short a run", varied(3000) + strings.Repeat(passage, 3), false},
		{"few copies of a long passage", varied(3000) + strings.Repeat(varied(1500), 3), false},
		{"loop that ended", strings.Repeat(passage, 30) + varied(6000), false},
		{"short text", strings.Repeat("ab", 100), false},
	} {
		if got := reasoningLooping(c.text); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestLoopGuardCheck(t *testing.T) {
	loop := strings.Repeat("Let me reconsider the approach once more. ", 200)
	var g loopGuard
	// Only a reasoning part still streaming counts: a finished one, or text.
	if e := g.check([]ai.UIMessagePart{{Type: "reasoning", State: "done", Text: loop}, {Type: "text", State: "streaming", Text: loop}}); e != nil {
		t.Fatalf("finished reasoning / text tripped the guard: %v", e)
	}
	e := g.check([]ai.UIMessagePart{{Type: "reasoning", State: "streaming", Text: loop}})
	if e == nil || e.Message != ReasoningLoopMessage || e.Name != "ReasoningLoopError" {
		t.Fatalf("loop not caught: %+v", e)
	}
	// The retry shell must not take it for a transient error.
	if isRetryableTurnError(e) || classifyRetry(e, time.Now()).Kind != "" {
		t.Fatal("a reasoning loop would be retried")
	}
}

// End to end: a model whose reasoning repeats one passage is stopped and
// the turn fails with the loop's message instead of thinking to the limit.
func TestRunReasoningLoopStops(t *testing.T) {
	passage := "Hmm, wait. Let me reconsider the whole approach before answering the question.\n"
	l := &llm{script: []func(http.ResponseWriter, http.Flusher){func(w http.ResponseWriter, f http.Flusher) {
		io.WriteString(w, chunk(`{"role":"assistant","reasoning_content":"Start."}`, ""))
		for i := 0; i < 2000; i++ {
			d, _ := json.Marshal(map[string]any{"reasoning_content": passage})
			if _, err := io.WriteString(w, chunk(string(d), "")); err != nil {
				return
			}
			f.Flush()
		}
		io.WriteString(w, chunk(`{"content":"done"}`, "stop"))
		io.WriteString(w, "data: [DONE]\n\n")
		f.Flush()
	}}}
	b, th := newFakeBridge(), &fakeThreads{}
	_, fin := startTurn(t, l, b, th, nil)
	if fin.Error == nil || fin.Error.Name != "ReasoningLoopError" || fin.Error.Message != ReasoningLoopMessage {
		t.Fatalf("finish = %+v (outcome %v)", fin.Error, fin.Outcome != nil)
	}
}
