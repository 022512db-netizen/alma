//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B23 (PLAN.md "B23 design"): the turn controls' /ws/threads sequences,
// recorded once in node mode and shared by node, go, go-proxy and
// ALMA_GO_TURNS=1 go. Stop and steer stayed in Node in B23; this golden is
// what the B2x move to Go must reproduce byte for byte. Since B24, ALMA_GO_TURNS=1
// go serves the stop and the steer of a Go turn in Go (ct_gen_b24_test.go proves
// who served each from the server log) and still matches it.
//
// Projection. Each scenario keeps the events naming its thread, in order:
//   - message_delta and the streaming message_updated writes are dropped
//     (their count follows the stream's timing and the row-write throttle);
//     a message_updated that carries metadata.stopped is kept;
//   - every other event keeps its type and the fields the ledger reads;
//   - adjacent identical lines are collapsed (a repeated stopped write).
// After the turn settles, the active path's rows are listed (role, the
// stopped flag, part types and states, text).

func goldenCompare(t *testing.T, name string, lines []string) {
	t.Helper()
	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", name)
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", out)
		return
	}
	want, _ := os.ReadFile(golden)
	if out != string(want) {
		t.Fatalf("differs from %s; got:\n%s\nwant:\n%s", golden, out, want)
	}
}

type b23Rec struct {
	t     *testing.T
	c     *ctClient
	ws    *ctWS
	n     *b22Norm
	lines []string
}

func (r *b23Rec) line(s string) { r.lines = append(r.lines, s) }

// rowLabel names a row id (and its UI message id part) on first sight.
func (r *b23Rec) rowLabel(id string) string {
	if id == "" {
		return "-"
	}
	if i := strings.LastIndex(id, "--"); i >= 0 {
		r.n.add(id[i+2:])
	}
	r.n.add(id)
	return r.n.str(id)
}

// project appends the projected events of thread tid since mark.
func (r *b23Rec) project(mark int, tid string) {
	var prev string
	for _, m := range r.ws.since(mark) {
		if dig(m, "data", "id") != tid && dig(m, "data", "threadId") != tid {
			continue
		}
		s := r.proj(m)
		if s == "" || s == prev {
			continue
		}
		prev = s
		r.line("  ws " + s)
	}
}

func (r *b23Rec) proj(m map[string]any) string {
	typ := str(m["type"])
	d, _ := m["data"].(map[string]any)
	switch typ {
	case "message_delta":
		return ""
	case "message_updated":
		if dig(d, "metadata", "stopped") != true {
			return ""
		}
		return "message_updated " + r.rowLabel(str(d["id"])) + " stopped"
	case "message_added":
		s := "message_added " + str(dig(d, "message", "role")) + " " + r.rowLabel(str(d["id"])) + " parent=" + r.rowLabel(str(d["parentId"]))
		if dig(d, "metadata", "steering") == true {
			s += " steering"
		}
		return s
	case "thread_generating":
		s := "thread_generating " + b23v(d["isGenerating"])
		if v, ok := d["reason"]; ok {
			s += " reason=" + b23v(v)
		}
		return s
	case "generation_stopped", "generation_started":
		return typ + " " + strings.Join(sortedKeys(d), ",")
	case "generation_completed":
		return "generation_completed assistant=" + r.rowLabel(str(d["assistantMessageId"])) + " turnEndReason=" + str(d["turnEndReason"]) + " toolCalls=" + b23v(d["toolCallsCount"])
	case "generation_error":
		return "generation_error"
	case "message_deleted":
		return "message_deleted " + r.rowLabel(str(d["id"]))
	}
	// Thread metadata, usage meters, titles, tool progress: not the
	// control sequence (and some are timed).
	return ""
}

// b23v is a JSON value as JSON text (bools, numbers, null).
func b23v(v any) string { return string(mustJSON(v)) }

func sortedKeys(m map[string]any) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// rows lists the thread's active path.
func (r *b23Rec) rows(tid string) {
	ids, rows := tfRows(r.t, r.c, tid)
	for _, id := range ids {
		row := rows[id]
		var parts []string
		ps, _ := dig(row, "message", "parts").([]any)
		for _, p := range ps {
			pt := str(dig(p, "type"))
			if pt == "step-start" {
				continue
			}
			s := pt
			if st := str(dig(p, "state")); st != "" {
				s += ":" + st
			}
			parts = append(parts, s)
		}
		stopped := "-"
		if v := dig(row, "metadata", "stopped"); v != nil {
			stopped = b23v(v)
		}
		r.line("  row " + str(dig(row, "message", "role")) + " " + r.rowLabel(id) + " stopped=" + stopped +
			" parts=[" + strings.Join(parts, " ") + "] text=" + r.n.str(assistantText(row)))
	}
}

// settle waits for the end of a stopped turn: thread_generating false, then
// generation_stopped and the stopped row write, then the server reads idle.
func (r *b23Rec) settleStopped(mark int, tid string) {
	r.ws.waitFor(mark, 15*time.Second, "thread_generating false", func(m map[string]any) bool {
		return threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == false
	})
	r.ws.waitFor(mark, 15*time.Second, "generation_stopped", func(m map[string]any) bool {
		return m["type"] == "generation_stopped" && dig(m, "data", "threadId") == tid
	})
	r.ws.tryWaitFor(mark, 5*time.Second, func(m map[string]any) bool {
		return m["type"] == "message_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "stopped") == true
	})
	tfIdle(r.t, r.c, tid)
	// Late writes of the stopped turn (Go's /turn/row stopped, finalize).
	time.Sleep(700 * time.Millisecond)
}

func (r *b23Rec) waitAssistant(mark int, tid string) string {
	added := r.ws.waitFor(mark, 30*time.Second, "assistant message_added", func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "assistant"
	})
	return str(dig(added, "data", "id"))
}

func (r *b23Rec) waitJSON(mark int, tid, substr, what string) {
	r.ws.waitFor(mark, 30*time.Second, what, func(m map[string]any) bool {
		if dig(m, "data", "threadId") != tid && dig(m, "data", "id") != tid {
			return false
		}
		return strings.Contains(string(mustJSON(m)), substr)
	})
}

// waitAppend waits for the text_append that streams the reply's last word:
// the client has then seen all of it.
func (r *b23Rec) waitAppend(mark int, tid, last string) {
	r.ws.waitFor(mark, 30*time.Second, "streamed "+last, func(m map[string]any) bool {
		if dig(m, "data", "threadId") != tid && dig(m, "data", "id") != tid {
			return false
		}
		return strings.Contains(string(mustJSON(m)), `"type":"text_append"`) && strings.Contains(string(mustJSON(m)), `"text":"`+last+`"`)
	})
}

// TestCtGenB23Control records stop and steer (PLAN.md "B23 design").
func TestCtGenB23Control(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	newThread := func() string {
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		r.n.add(tid)
		return tid
	}

	// 1. Stop mid-stream (text). The stop is sent once the client has seen
	// the last word, so the stopped row must hold all of the streamed text.
	{
		tid := newThread()
		llm.On(tfStream("ct-b23-stop-text"), mockllm.Reply{Text: "partial words here", Hold: true})
		// route: WS /ws/threads
		mark := generate(t, ws, tid, model, "ct-b23-stop-text")
		r.waitAssistant(mark, tid)
		r.waitAppend(mark, tid, "here")
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		r.settleStopped(smark, tid)
		r.line("stop mid-stream text")
		r.project(mark, tid)
		r.rows(tid)
	}

	// 2. Stop mid-tool-call: the model is still streaming a tool call's
	// input (the arguments never complete).
	{
		tid := newThread()
		llm.On(tfStream("ct-b23-stop-toolinput"), mockllm.Reply{Text: "running it", Hold: true,
			ToolCalls: []mockllm.ToolCall{{ID: "call_ct_b23_partial", Name: "Bash", Args: `{"command":"echo ct-b23-never","description":"never comp`}}})
		mark := generate(t, ws, tid, model, "ct-b23-stop-toolinput")
		r.waitAssistant(mark, tid)
		r.waitJSON(mark, tid, "call_ct_b23_partial", "tool input streaming")
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		r.settleStopped(smark, tid)
		r.line("stop mid-tool-call")
		r.project(mark, tid)
		r.rows(tid)
	}

	// 3. Stop during a Node-executed tool (a long Bash): the foreground
	// process is killed and the model is never called with a result.
	{
		tid := newThread()
		dir := t.TempDir()
		marker := filepath.Join(dir, "ct-b23-ran")
		llm.On(func(rq *mockllm.Request) bool { return rq.Stream && rq.HasToolResult("call_ct_b23_sleep") }, mockllm.Reply{Text: "should not be asked"})
		llm.Once(tfStream("ct-b23-stop-tool"), mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: "call_ct_b23_sleep", Name: "Bash",
				Args: string(mustJSON(map[string]any{"command": "sleep 3 && touch " + marker, "description": "ct b23 long tool"}))}},
		})
		mark := generate(t, ws, tid, model, "ct-b23-stop-tool")
		r.waitAssistant(mark, tid)
		r.waitJSON(mark, tid, "input-available", "tool running")
		time.Sleep(500 * time.Millisecond) // the process has started
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		r.settleStopped(smark, tid)
		r.line("stop during a node tool")
		r.project(mark, tid)
		r.rows(tid)
		if _, ok := llm.WaitFor(200*time.Millisecond, func(rq *mockllm.Request) bool { return rq.HasToolResult("call_ct_b23_sleep") }); ok {
			t.Fatal("the model was called with the stopped tool's result")
		}
		time.Sleep(3500 * time.Millisecond) // past the sleep, had it lived
		if _, err := os.Stat(marker); err == nil {
			t.Fatal("the stopped Bash ran to the end")
		}
	}

	// 4. Steer mid-stream: the steer joins the running turn.
	{
		tid := newThread()
		llm.On(tfStream("ct-b23-steer-in"), mockllm.Reply{Text: "steered answer"})
		llm.On(tfStream("ct-b23-steer-base"), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
		mark := generate(t, ws, tid, model, "ct-b23-steer-base")
		r.waitAssistant(mark, tid)
		r.waitJSON(mark, tid, "text_append", "streamed text")
		smark := tfSend(ws, "steer_generation", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser("ct-b23-steer-in now"), "enabledMCPServerIds": []any{}})
		ws.waitFor(smark, 10*time.Second, "steering row", func(m map[string]any) bool {
			return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "steering") == true
		})
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		time.Sleep(500 * time.Millisecond)
		r.line("steer mid-stream")
		r.project(mark, tid)
		r.rows(tid)
	}

	// 5. Stop of an already finished turn: a reset, never a stop.
	{
		tid := newThread()
		llm.On(tfStream("ct-b23-done"), mockllm.Reply{Text: "all done"})
		mark := generate(t, ws, tid, model, "ct-b23-done")
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		ws.waitFor(smark, 5*time.Second, "reset", func(m map[string]any) bool {
			return threadEvent("thread_generating", tid)(m) && dig(m, "data", "reason") == "reset"
		})
		time.Sleep(300 * time.Millisecond)
		r.line("stop after the turn finished")
		r.project(smark, tid)
		r.rows(tid)
	}

	// 6. Double stop: the first stops the turn, the second is a reset.
	{
		tid := newThread()
		llm.On(tfStream("ct-b23-double"), mockllm.Reply{Text: "held text", Hold: true})
		mark := generate(t, ws, tid, model, "ct-b23-double")
		r.waitAssistant(mark, tid)
		r.waitAppend(mark, tid, "text")
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		ws.waitFor(smark, 5*time.Second, "second stop's reset", func(m map[string]any) bool {
			return threadEvent("thread_generating", tid)(m) && dig(m, "data", "reason") == "reset"
		})
		r.settleStopped(smark, tid)
		r.line("double stop")
		start := len(r.lines)
		r.project(mark, tid)
		// The stopped turn's finalize may write `stopped` a second time, and
		// whether that lands before the projection is timing (it did in the
		// recording, not on every run). The record is that the reply is
		// stopped and the second stop is a reset: one stopped update.
		seen := map[string]bool{}
		kept := r.lines[:start]
		for _, l := range r.lines[start:] {
			if strings.HasPrefix(strings.TrimSpace(l), "ws message_updated ") && strings.HasSuffix(l, " stopped") {
				if seen[l] {
					continue
				}
				seen[l] = true
			}
			kept = append(kept, l)
		}
		r.lines = kept
		r.rows(tid)
	}

	// 7. Stop racing the turn's completion. Which one wins is timing, so
	// only the invariants are recorded: one terminal event, a settled
	// thread, the reply on the path, and isGenerating:false without a reason
	// exactly once (a losing stop is a reset).
	{
		tid := newThread()
		llm.On(tfStream("ct-b23-race"), mockllm.Reply{Text: "quick reply"})
		var verdict []string
		for i := 0; i < 3; i++ {
			mark := generate(t, ws, tid, model, "ct-b23-race "+itoa(i))
			r.waitAssistant(mark, tid)
			smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
			ws.waitFor(smark, 15*time.Second, "end", func(m map[string]any) bool {
				return threadEvent("thread_generating", tid)(m) && dig(m, "data", "isGenerating") == false
			})
			tfIdle(t, c, tid)
			time.Sleep(500 * time.Millisecond)
			terminal, falses := 0, 0
			for _, m := range ws.since(mark) {
				if dig(m, "data", "threadId") != tid && dig(m, "data", "id") != tid {
					continue
				}
				switch {
				case m["type"] == "generation_completed" || m["type"] == "generation_stopped":
					terminal++
				case m["type"] == "thread_generating" && dig(m, "data", "isGenerating") == false && dig(m, "data", "reason") == nil:
					falses++
				}
			}
			ids, _ := tfRows(t, c, tid)
			verdict = append(verdict, "terminal="+itoa(terminal)+" generating-false="+itoa(falses)+" rows="+itoa(len(ids)))
		}
		r.line("stop racing completion")
		for _, v := range verdict {
			r.line("  " + v)
		}
	}

	goldenCompare(t, "gen-b23.golden.txt", r.lines)
}
