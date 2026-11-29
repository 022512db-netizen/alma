//go:build contract

package contract

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(compactdecide) C7: prepareTurnRequest's turn-start compaction
// decision (the usage anchor, the wire/estimate ratio, the after-summary
// skip, the heuristic without a measured usage, the churn guard) is made in
// Go. Thread A's last usage is far below the threshold; thread B's is over
// it and the turn compacts; thread C's is over it with nothing compactable
// before the keep boundary (the churn guard skips); thread D was compacted
// by hand, so its next send skips the usage check; thread E has no measured
// usage (the heuristic decides). The [AutoCompact] log lines, the
// broadcasts and the rows are the same in node and go modes
// (contract/testdata/c7-decide.golden.txt, recorded in node mode); in go
// mode the log shows Go decided every send, and with ALMA_NODE_COMPACT_DECIDE=1
// that it decided none.

// c7Pad makes the seeded turns big enough that a short summary saves tokens.
var c7Pad = strings.Repeat(" filler", 60)

// c7From is the measured message's id in a pre-request check line.
var c7From = regexp.MustCompile(`from (\S+?)( \+|,)`)

// c7Estimate is an estimate or a ratio in a log line: the injected context
// (the time) changes them by a token from run to run. The Go decision's
// numbers are checked against Node's in internal/turns' compact-decide
// fixtures instead.
var c7Estimate = regexp.MustCompile(`\d+\.\d+|(heuristic |estimatedCurrentTokens=|Tokens: |-> )\d+|(saved=|tokens=)-?\d+`)

// c7InGo reports whether the Go server decides (go modes, no kill switch).
func c7InGo() bool {
	return strings.HasPrefix(ctServer(), "go") && os.Getenv("ALMA_NODE_COMPACT_DECIDE") != "1" && os.Getenv("ALMA_NODE_COMPACT") != "1"
}

func TestC7TurnStartCompactDecide(t *testing.T) {
	c := newClient(t)
	ctSandboxHome(t, c)
	llm := ctLLM(t)
	model := b6Provider(t, c, "custom", llm.URL+"/v1", "mock-c7", map[string]any{"apiFormat": "openai-chat"})
	provider, _, _ := strings.Cut(model, ":")
	const window = 200000
	b6WindowModel(t, c, model, window)
	ws := wsDial(t, "/ws/threads")
	r := &c4Rec{t: t, labels: map[string]string{}}
	isSummary := func(q *mockllm.Request) bool {
		return q.Stream && strings.Contains(q.LastUserText(), "full conversation to compact")
	}
	logged := func() int { return len(b24Log(t)) }
	compactedTokens := map[float64]bool{}
	// send runs one turn and returns its events.
	send := func(tid, text string, usage *mockllm.Usage) []map[string]any {
		llm.Once(func(q *mockllm.Request) bool {
			return q.Stream && !isSummary(q) && strings.Contains(q.LastUserText(), text)
		}, mockllm.Reply{Text: text + "-reply" + c7Pad, Usage: usage})
		from := logged()
		evs := turnEvents(t, ws, generate(t, ws, tid, model, text+c7Pad), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("turn %q did not complete; types %v", text, evTypes(evs))
		}
		if b24HasLog(t) {
			got := strings.Count(b24Log(t)[from:], "[compactdecide] turn-start compaction decided in Go")
			if c7InGo() && got != 1 {
				t.Errorf("turn %q: Go decided %d times, want 1", text, got)
			}
			if !c7InGo() && got != 0 {
				t.Errorf("turn %q: Go decided %d times with the decision in Node", text, got)
			}
			if strings.Contains(b24Log(t)[from:], "[GoTurnCompactDecide]") {
				t.Errorf("turn %q: the bridge fell back", text)
			}
		}
		for _, ev := range evs {
			if ev["type"] == "context_compacted" && dig(ev, "data", "success") == true {
				compactedTokens[c4Tokens(t, dig(ev, "data", "compactedTokens"))] = true
			}
		}
		return evs
	}
	// record writes the thread's events, rows and the decision's log lines
	// since from.
	record := func(label, tid string, evs []map[string]any, from int) {
		r.line("thread %s compacted=%v", label, indexOf(evs, 0, isType("context_compaction_started")) >= 0)
		var kept []map[string]any
		for _, ev := range evs {
			// The gauge: whether the turn-end one lands before
			// generation_completed differs by mode (C4/C5 check it).
			if ev["type"] == "context_usage_update" {
				continue
			}
			kept = append(kept, ev)
		}
		r.events(kept, window)
		r.rows(c, tid, compactedTokens)
		if !b24HasLog(t) {
			return
		}
		for _, l := range strings.Split(b24Log(t)[from:], "\n") {
			// Go running the compaction itself is C5's (go modes only); the
			// turn-end overflow check may log after the turn's last frame.
			if strings.Contains(l, "Go compacts (C5)") || strings.Contains(l, "Post-response overflow detected") {
				continue
			}
			if i := strings.Index(l, "[AutoCompact]"); i >= 0 {
				l = c7From.ReplaceAllStringFunc(strings.ReplaceAll(strings.ReplaceAll(l[i:], tid, "<thread>"), provider, "<provider>"), func(m string) string {
					sm := c7From.FindStringSubmatch(m)
					return "from " + r.label(sm[1]) + sm[2]
				})
				l = c7Estimate.ReplaceAllStringFunc(l, func(m string) string {
					if j := strings.IndexAny(m, " ="); j >= 0 {
						return m[:j+1] + "<n>"
					}
					return "<n>"
				})
				r.line("log %s %s", label, l)
			}
		}
	}
	newThread := func() string { return str(ctThread(t, c, map[string]any{"model": model})["id"]) }

	// A: measured far below the threshold.
	{
		tid, from := newThread(), logged()
		send(tid, "ct-c7-a-seed-0", &mockllm.Usage{Input: 1000, Output: 20})
		evs := send(tid, "ct-c7-a-go", &mockllm.Usage{Input: 1100, Output: 20})
		record("A", tid, evs, from)
	}
	// B: measured over the threshold; the turn compacts.
	{
		tid, from := newThread(), logged()
		for i := 0; i < 4; i++ {
			send(tid, fmt.Sprintf("ct-c7-b-seed-%d", i), &mockllm.Usage{Input: 1000 * (i + 1), Output: 20})
		}
		send(tid, "ct-c7-b-seed-4", &mockllm.Usage{Input: 190000, Output: 20})
		llm.Once(func(q *mockllm.Request) bool {
			return isSummary(q) && strings.Contains(q.LastUserText(), "ct-c7-b-seed-0")
		},
			mockllm.Reply{Text: "## ct-c7-summary-b"})
		evs := send(tid, "ct-c7-b-go", &mockllm.Usage{Input: 3000, Output: 20})
		if indexOf(evs, 0, isType("context_compaction_started")) < 0 {
			t.Fatalf("B did not compact; types %v", evTypes(evs))
		}
		record("B", tid, evs, from)
	}
	// C: over the threshold with only one turn before it (churn guard).
	{
		tid, from := newThread(), logged()
		send(tid, "ct-c7-c-seed-0", &mockllm.Usage{Input: 190000, Output: 20})
		evs := send(tid, "ct-c7-c-go", &mockllm.Usage{Input: 190100, Output: 20})
		if indexOf(evs, 0, isType("context_compaction_started")) >= 0 {
			t.Fatalf("C compacted; types %v", evTypes(evs))
		}
		record("C", tid, evs, from)
	}
	// D: compacted by hand; the next send skips the usage check.
	{
		tid, from := newThread(), logged()
		for i := 0; i < 4; i++ {
			send(tid, fmt.Sprintf("ct-c7-d-seed-%d", i), &mockllm.Usage{Input: 1000 * (i + 1), Output: 20})
		}
		llm.Once(func(q *mockllm.Request) bool {
			return isSummary(q) && strings.Contains(q.LastUserText(), "ct-c7-d-seed-0")
		},
			mockllm.Reply{Text: "## ct-c7-summary-d"})
		mark := ws.mark()
		ans := c.post("/api/threads/"+esc(tid)+"/compact", map[string]any{}).Want(200).Obj()
		if ans["success"] != true {
			t.Fatalf("D manual compact: %v", ans)
		}
		ev := ws.waitFor(mark, 30*time.Second, "context_compacted", func(m map[string]any) bool {
			return m["type"] == "context_compacted" && dig(m, "data", "threadId") == tid
		})
		compactedTokens[c4Tokens(t, dig(ev, "data", "compactedTokens"))] = true
		evs := send(tid, "ct-c7-d-go", &mockllm.Usage{Input: 2000, Output: 20})
		record("D", tid, evs, from)
	}
	// E: no measured usage (inputTokens 0); the heuristic decides.
	{
		tid, from := newThread(), logged()
		send(tid, "ct-c7-e-seed-0", &mockllm.Usage{})
		evs := send(tid, "ct-c7-e-go", &mockllm.Usage{})
		record("E", tid, evs, from)
	}
	goldenCompare(t, "c7-decide.golden.txt", r.lines)
}
