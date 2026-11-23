//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(compaction) C3: a Go turn makes its mid-turn compaction's
// summary call on its own provider stack. The summariser requests (the
// first one, cut off by the output limit, and generateSummaryText's retry),
// the headers that reach the provider and the aux_usage_records rows are the
// same in node and go modes (contract/testdata/c3-summary.golden.txt,
// recorded in node mode).
// c3Stamp is a sent-at or local-time stamp in the transcript (with its
// weekday), which moves between runs.
var c3Stamp = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}:\d{2}(\.\d+Z)?( \(?(Mon|Tue|Wed|Thu|Fri|Sat|Sun)[a-z]*)?`)

// c3Context is the context prepended to each user message (date, mood,
// fatigue), which moves with the clock and the app's state.
var c3Context = regexp.MustCompile(`\[Context: .*?\]\\n\\n\[Message sent-at`)

func TestC3MidTurnSummaryRequest(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	model := b6Provider(t, c, "moonshot", llm.URL+"/v1", "mock-c3", nil)
	pid, _, _ := strings.Cut(model, ":")
	b6WindowModel(t, c, model, 200000)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	for i := 0; i < 5; i++ {
		llm.Once(func(r *mockllm.Request) bool {
			return r.Stream && strings.Contains(r.LastUserText(), fmt.Sprintf("ct-c3-seed-%d hello", i))
		}, mockllm.Reply{Text: fmt.Sprintf("ct-c3-reply-%d", i)})
		evs := turnEvents(t, ws, generate(t, ws, tid, model, fmt.Sprintf("ct-c3-seed-%d hello", i)), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("seed %d did not complete; types %v", i, evTypes(evs))
		}
	}

	isSummary := func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(r.LastUserText(), "full conversation to compact")
	}
	// The first summary is cut off by the output limit; the retry is not.
	llm.Once(isSummary, mockllm.Reply{Text: "## ct-c3-partial", FinishReason: "length", Usage: &mockllm.Usage{Input: 900, Output: 40}})
	llm.On(isSummary, mockllm.Reply{Text: "## ct-c3-summary", Usage: &mockllm.Usage{Input: 950, Output: 30}})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult("call_ct_c3") }, mockllm.Reply{Text: "ct-c3 done"})
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), "ct-c3-go") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: "call_ct_c3", Name: "Bash", Args: `{"command":"echo ct-c3-ok","description":"contract test"}`}},
		Usage:     &mockllm.Usage{Input: 190000, Output: 20},
	})
	evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-c3-go"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	done := indexOf(evs, 0, isType("context_compacted"))
	if done < 0 || dig(evs[done], "data", "success") != true {
		t.Fatalf("compaction events; types %v", evTypes(evs))
	}

	var lines []string
	for _, r := range llm.Requests() {
		r := r
		if !isSummary(&r) {
			continue
		}
		lines = append(lines, "request "+r.Method+" "+r.Path)
		var hs []string
		for k, v := range r.Header {
			k = strings.ToLower(k)
			if strings.HasPrefix(k, "x-alma-") || k == "x-session-id" {
				val := strings.Join(v, ",")
				if k == "x-session-id" && val == tid {
					val = "THREAD" // Node 9e1257bd1: the turn's chat
				}
				hs = append(hs, k+": "+val)
			}
		}
		sort.Strings(hs)
		lines = append(lines, "hint headers: "+strings.Join(hs, "; "))
		var body any
		if err := json.Unmarshal(r.Body, &body); err != nil {
			t.Fatalf("summary body: %v", err)
		}
		pretty, _ := json.MarshalIndent(body, "", "  ")
		norm := c3Context.ReplaceAllString(string(pretty), `[Context: <context>]\n\n[Message sent-at`)
		lines = append(lines, c3Stamp.ReplaceAllString(norm, "<time>"))
	}
	if len(lines) != 6 {
		t.Fatalf("%d summary requests, want the cut-off one and its retry", len(lines)/3)
	}

	// The indicator keeps the retry's summary.
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	var kept string
	for _, m := range msgs {
		if dig(m, "metadata", "isCompactionIndicator") == true {
			kept = str(dig(m, "metadata", "compactionSummary"))
		}
	}
	if !strings.Contains(kept, "ct-c3-summary") || strings.Contains(kept, "ct-c3-partial") {
		t.Fatalf("indicator summary %q", kept)
	}

	// withUsageTracking(purpose 'tool'): one row per summariser call.
	rows, err := db.Query(`SELECT purpose, model, provider_id, thread_id, input_tokens, output_tokens, total_tokens FROM aux_usage_records
		WHERE provider_id = ? AND input_tokens IN (900, 950) ORDER BY input_tokens`, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var purpose, m, p, th string
		var in, out, total int
		if err := rows.Scan(&purpose, &m, &p, &th, &in, &out, &total); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, fmt.Sprintf("usage %s %s same-provider=%v same-thread=%v in=%d out=%d total=%d",
			purpose, strings.TrimPrefix(m, p+":"), p == pid, th == tid, in, out, total))
	}
	goldenCompare(t, "c3-summary.golden.txt", lines)
}
