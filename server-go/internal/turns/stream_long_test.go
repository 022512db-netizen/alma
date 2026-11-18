package turns

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A multi-step agentic turn whose steps stream one word per chunk (~20k
// chunks a step, as a slow provider does) finishes in about the time it
// takes to stream it: the per-chunk work does not grow with the reply.
func TestRunLongOneWordStreamFinishes(t *testing.T) {
	const words = 21000
	const steps = 4
	word := func(w io.Writer, f http.Flusher, step int) {
		io.WriteString(w, chunk(fmt.Sprintf(`{"role":"assistant","content":"step %d "}`, step), ""))
		for i := 0; i < words; i++ {
			io.WriteString(w, chunk(`{"content":"word "}`, ""))
			if i%64 == 0 {
				f.Flush()
			}
		}
	}
	var script []func(http.ResponseWriter, http.Flusher)
	for s := 0; s < steps; s++ {
		s := s
		script = append(script, func(w http.ResponseWriter, f http.Flusher) {
			word(w, f, s)
			io.WriteString(w, chunk(fmt.Sprintf(`{"tool_calls":[{"index":0,"id":"call_%d","type":"function","function":{"name":"echo","arguments":"{\"text\":\"hi\"}"}}]}`, s), ""))
			io.WriteString(w, chunk(`{}`, "tool_calls"))
			io.WriteString(w, "data: [DONE]\n\n")
			f.Flush()
		})
	}
	script = append(script, sse(chunk(`{"role":"assistant","content":"done"}`, ""), chunk(`{}`, "stop")))
	l := &llm{script: script}
	b, th := newFakeBridge(), &fakeThreads{}
	start := time.Now()
	_, fin := startTurnWithin(t, l, b, th, func(p map[string]any) {
		p["streamTimeoutMs"] = 60000
		p["tools"] = []any{map[string]any{"name": "echo", "type": "function", "inputSchema": map[string]any{
			"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}}}
	}, 90*time.Second)
	took := time.Since(start)
	if fin.Error != nil || fin.Outcome == nil {
		t.Fatalf("finish = %+v", fin)
	}
	if len(b.tools) != steps || len(l.bodies) != steps+1 {
		t.Fatalf("tools = %d, requests = %d", len(b.tools), len(l.bodies))
	}
	var last string
	for _, r := range b.rows {
		if len(r.Message) > 0 {
			last = string(r.Message)
		}
	}
	if n := strings.Count(last, "word "); n != steps*words {
		t.Fatalf("last row carries %d words, want %d", n, steps*words)
	}
	t.Logf("turn took %v", took)
	// About 2 s on mac2 and 7 s on the WSL box; over a minute unfixed.
	if took > 20*time.Second {
		t.Fatalf("turn took %v: the per-chunk work grows with the reply", took)
	}
}
