//go:build contract

package contract

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Stopping a reply while its conversation is being compacted ends the
// compaction with it (Discord: tangcuyu). Before, a stop in the middle of a
// reply left the summary call running: the clients kept "Compacting…" up and
// the next message waited, with nothing shown, until that call ended. A stop
// before the reply either never closed the compaction (Node awake) or turned
// the thread's auto-compaction off (Node asleep).
func TestCtStopDuringCompaction(t *testing.T) {
	if ctServer() != "go" {
		t.Skip("Go's own compaction; Node lets the summary call run on")
	}
	full := &mockllm.Usage{Input: 190000, Output: 20}
	const slow, soon = 25 * time.Second, 6 * time.Second

	for _, k := range []struct {
		name string
		// midTurn: the reply's first step fills the window, so the
		// compaction runs between two steps, not before the first.
		midTurn bool
	}{{"presend", false}, {"midturn", true}} {
		t.Run(k.name, func(t *testing.T) {
			c := newClient(t)
			ctSandboxHome(t, c)
			ctActivityOff(t, c)
			llm := ctLLM(t)
			model := b6Provider(t, c, "moonshot", llm.URL+"/v1", "mock-stop-"+k.name, nil)
			b6WindowModel(t, c, model, 200000)
			ws := wsDial(t, "/ws/threads")
			isSummary := func(q *mockllm.Request) bool {
				b := string(q.Body)
				return strings.Contains(b, "You are writing a context checkpoint") || strings.Contains(b, "You are updating a context checkpoint")
			}
			turnOf := func(text string) func(q *mockllm.Request) bool {
				return func(q *mockllm.Request) bool {
					return q.Stream && !isSummary(q) && strings.Contains(q.LastUserText(), text)
				}
			}
			tag := "ct-stopcompact-" + k.name
			tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
			for i := 0; i < 5; i++ {
				text := fmt.Sprintf("%s-seed-%d hello", tag, i)
				reply := mockllm.Reply{Text: fmt.Sprintf("%s-reply-%d", tag, i) + c5Pad}
				if i == 4 && !k.midTurn {
					reply.Usage = full
				}
				llm.Once(turnOf(text), reply)
				turnEvents(t, ws, generate(t, ws, tid, model, text+c5Pad), tid)
			}
			summaries := func() (n int) {
				for _, q := range llm.Requests() {
					if isSummary(&q) {
						n++
					}
				}
				return n
			}
			llm.Once(isSummary, mockllm.Reply{Text: "## too late", Wait: slow})
			if k.midTurn {
				llm.Once(turnOf(tag+"-go"), mockllm.Reply{Usage: full, ToolCalls: []mockllm.ToolCall{
					{ID: "call_" + k.name, Name: "Bash", Args: `{"command":"echo hi","description":"contract test"}`}}})
			}
			of := func(typ string) func(map[string]any) bool {
				return func(m map[string]any) bool {
					return m["type"] == typ && (dig(m, "data", "threadId") == tid || dig(m, "data", "id") == tid)
				}
			}
			mark := generate(t, ws, tid, model, tag+"-go")
			ws.waitFor(mark, 20*time.Second, "the compaction's start", of("context_compaction_started"))
			for end := time.Now().Add(10 * time.Second); summaries() == 0 && time.Now().Before(end); {
				time.Sleep(20 * time.Millisecond)
			}
			before := summaries()

			stopped := time.Now()
			ws.send(map[string]any{"type": "stop_generation", "data": map[string]any{"threadId": tid}})
			done := ws.waitFor(mark, soon, "the stopped compaction's end", of("context_compacted"))
			if dig(done, "data", "success") != false {
				t.Errorf("the stopped compaction reports %v", done["data"])
			}
			t.Logf("closed %v after the stop", time.Since(stopped).Round(10*time.Millisecond))

			// The next message is answered at once, not after the old call.
			llm.On(isSummary, mockllm.Reply{Text: "## summary in time"})
			llm.On(turnOf(tag+"-next"), mockllm.Reply{Text: tag + "-next-reply"})
			sent := time.Now()
			next := generate(t, ws, tid, model, tag+"-next")
			ws.waitFor(next, soon, "the next message's reply", of("generation_completed"))
			t.Logf("answered in %v", time.Since(sent).Round(10*time.Millisecond))
			if !k.midTurn && summaries() == before {
				t.Errorf("the thread at 95%% was not compacted again: the stop turned auto-compaction off")
			}
		})
	}
}
