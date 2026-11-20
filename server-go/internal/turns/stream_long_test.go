package turns

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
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
	if took > 20*time.Second && !raceEnabled {
		t.Fatalf("turn took %v: the per-chunk work grows with the reply", took)
	}
}

// The subagent loop's twin of TestRunLongOneWordStreamFinishes: a
// multi-step subagent run with progress, whose steps stream one word per
// chunk after tool calls with a long string input, finishes in about the
// time it takes to stream it, and its deltas rebuild the whole reply.
func TestSubagentLongOneWordStreamFinishes(t *testing.T) {
	const words = 40000
	const steps = 4
	long := strings.Repeat("x", 20000)
	var script []func(http.ResponseWriter, http.Flusher)
	for s := 0; s < steps; s++ {
		s := s
		script = append(script, func(w http.ResponseWriter, f http.Flusher) {
			io.WriteString(w, chunk(fmt.Sprintf(`{"role":"assistant","content":"step %d "}`, s), ""))
			for i := 0; i < words; i++ {
				io.WriteString(w, chunk(`{"content":"word "}`, ""))
				if i%64 == 0 {
					f.Flush()
				}
			}
			io.WriteString(w, chunk(fmt.Sprintf(`{"tool_calls":[{"index":0,"id":"call_%d","type":"function","function":{"name":"echo","arguments":"{\"text\":\"%s\"}"}}]}`, s, long), ""))
			io.WriteString(w, chunk(`{}`, "tool_calls"))
			io.WriteString(w, "data: [DONE]\n\n")
			f.Flush()
		})
	}
	script = append(script, sse(chunk(`{"role":"assistant","content":"done"}`, ""), chunk(`{}`, "stop")))
	l := &llm{script: script}
	start := time.Now()
	events := runSub(t, l, map[string]any{
		"runId": "long", "threadId": "t1", "providerId": "p1", "modelId": "m", "systemPrompt": "sub", "prompt": "go",
		"tools": []any{echoTool()}, "maxSteps": steps + 2, "progress": true, "deltaThreadId": "t1", "deltaMessageId": "m1",
	}, func(op string, raw json.RawMessage) any {
		switch op {
		case "validate":
			var v nodebridge.TurnValidateRequest
			_ = json.Unmarshal(raw, &v)
			return map[string]any{"success": true, "value": v.Input}
		case "tool":
			return map[string]any{"output": "ok"}
		}
		return map[string]any{}
	})
	took := time.Since(start)
	var end *subEvent
	var added json.RawMessage
	var appended strings.Builder
	for i := range events {
		switch events[i].Type {
		case "end":
			end = &events[i]
		case "added":
			added = events[i].Message
		case "delta":
			for _, d := range events[i].Deltas {
				if d["type"] == "text_append" {
					appended.WriteString(d["text"].(string))
				}
			}
		}
	}
	if end == nil || len(end.Error) > 0 || end.Text != "done" || end.Steps.Count != steps+1 {
		t.Fatalf("end %+v", end)
	}
	if n := strings.Count(string(added), "word ") + strings.Count(appended.String(), "word "); n != steps*words {
		t.Fatalf("deltas carry %d words, want %d", n, steps*words)
	}
	if n := strings.Count(string(end.FinalMessage), "word "); n != steps*words {
		t.Fatalf("final message carries %d words, want %d", n, steps*words)
	}
	t.Logf("subagent run took %v", took)
	// About 2 s on mac2; about 50 s unfixed.
	if took > 20*time.Second && !raceEnabled {
		t.Fatalf("subagent run took %v: the per-chunk work grows with the reply", took)
	}
}
