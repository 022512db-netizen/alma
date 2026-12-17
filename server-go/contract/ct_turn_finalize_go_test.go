//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turn-finalize): finalizeTurn's row update of a Go turn is Go's
// own (internal/turns/finalize.go): the settle pass, postGenMetadata (usage
// and timing, selections, turnEndReason) merged into the row's metadata,
// written before /turn/finish; Node reads the row back for message_updated,
// then sends generation_completed. The stored row and the two frames, as
// sent, must be byte-identical in node, go and go-proxy mode and with
// ALMA_NODE_TURN_FINALIZE=1 (the run's timings aside). The golden is recorded
// in node mode. The server log proves Go wrote:
// "[turn-finish] thread T: finalize of R written in Go"; a stopped turn
// never has it.

func turnFinalizeInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_TURN_FINALIZE") != "1" && os.Getenv("ALMA_NODE_TURN_TRACE") != "1"
}

// turnFinalizeTiming is the usage's timing: it varies by run.
var turnFinalizeTiming = regexp.MustCompile(`"(timeToFirstTokenMs|streamingDurationMs|tokensPerSecond|peakTokensPerSecond|reasoningStartedAt|reasoningDurationMs|reasoningDuration)":(-?[0-9][0-9.e+-]*)`)

// The auto-selected skills' ids are masked as C8 masks them (c8Skills): a
// hash of where the bundled skills are installed.

// turnFinalizeMemory is the memory job's later stamp: not the finalize's,
// and timed by the job.
var turnFinalizeMemory = regexp.MustCompile(`,"memoryExtracted":true,"memoryExtractedAt":"<ts>"`)

func turnFinalizeNorm(s string) string {
	s = turnFinalizeMemory.ReplaceAllString(turnFinalizeTiming.ReplaceAllString(turnRowNorm(s), `"$1":<n>`), "")
	return c8Skills.ReplaceAllString(s, `"autoSelectedSkills":<ids>`)
}

// turnFinalizeTimingShape says what the timing values are, not their numbers:
// whole non-negative milliseconds and a two-decimal rate.
func turnFinalizeTimingShape(meta string) string {
	var m struct {
		Usage map[string]json.RawMessage `json:"usage"`
	}
	if json.Unmarshal([]byte(meta), &m) != nil || m.Usage == nil {
		return "no usage"
	}
	var out []string
	for _, k := range []string{"timeToFirstTokenMs", "streamingDurationMs", "tokensPerSecond"} {
		raw, ok := m.Usage[k]
		if !ok {
			out = append(out, k+"=absent")
			continue
		}
		s := string(raw)
		var f float64
		if json.Unmarshal(raw, &f) != nil {
			out = append(out, k+"=not a number")
			continue
		}
		switch k {
		case "tokensPerSecond":
			dec := ""
			if i := strings.IndexByte(s, '.'); i >= 0 {
				dec = s[i+1:]
			}
			out = append(out, k+"="+boolStr(f >= 0 && len(dec) <= 2))
		default:
			out = append(out, k+"="+boolStr(f >= 0 && !strings.ContainsAny(s, ".e-")))
		}
	}
	return strings.Join(out, " ")
}

func TestCtTurnFinalizeGo(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	llm := ctLLM(t)
	pid, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	r.n.add(str(pid["id"]))
	var done []string
	newThread := func() string {
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		r.n.add(tid)
		return tid
	}
	// finished records the end of a finished turn: the last message_updated
	// of the row before generation_completed and generation_completed itself,
	// as sent; then the stored row.
	finished := func(mark int, tid, id string) {
		r.ws.waitFor(mark, 30*time.Second, "generation_completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
		tfIdle(t, c, tid)
		<-time.After(700 * time.Millisecond)
		r.project(mark, tid)
		msgs, raws := ws.since(mark), ws.rawSince(mark)
		last := -1
		for i, m := range msgs {
			if i >= len(raws) || dig(m, "data", "threadId") != tid {
				continue
			}
			switch m["type"] {
			case "message_updated":
				if dig(m, "data", "id") == id {
					last = i
				}
			case "generation_completed":
				if last >= 0 {
					r.line("  frame " + turnFinalizeNorm(r.n.str(raws[last])))
					r.line("  frame timing " + turnFinalizeTimingShape(string(mustJSON(dig(msgs[last], "data", "metadata")))))
				} else {
					r.line("  no message_updated before generation_completed")
				}
				r.line("  frame " + turnFinalizeNorm(r.n.str(raws[i])))
				last = -1
			}
		}
		msg, meta := turnRowStored(t, db, id)
		r.line("  stored message " + turnFinalizeNorm(r.n.str(msg)))
		r.line("  stored metadata " + turnFinalizeNorm(r.n.str(meta)))
		r.line("  stored timing " + turnFinalizeTimingShape(meta))
		r.line("  gallery rows " + itoa(turnRowGallery(t, db, id)))
		r.line("  fts " + r.n.str(turnRowFTS(t, db, id)))
		done = append(done, tid)
	}

	// 1. A text turn with every count the provider reports.
	{
		tid := newThread()
		llm.On(tfStream("ct-turnfinalize-text"), mockllm.Reply{Text: "ct-turnfinalize reply", Usage: &mockllm.Usage{Input: 120, Output: 30, Reasoning: 7, CachedInput: 40}})
		mark := generate(t, ws, tid, model, "ct-turnfinalize-text")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.line("finished text")
		finished(mark, tid, id)
	}

	// 2. A tool turn: two steps; the row carries the tool part.
	{
		tid := newThread()
		llm.On(func(rq *mockllm.Request) bool { return rq.Stream && rq.HasToolResult("call_ct_turnfinalize") },
			mockllm.Reply{Text: "ct-turnfinalize after the tool", Usage: &mockllm.Usage{Input: 200, Output: 11}})
		llm.Once(tfStream("ct-turnfinalize-tool"), mockllm.Reply{ToolCalls: []mockllm.ToolCall{{ID: "call_ct_turnfinalize", Name: "Bash",
			Args: string(mustJSON(map[string]any{"command": "printf ok", "description": "ct turnfinalize"}))}}, Usage: &mockllm.Usage{Input: 150, Output: 9}})
		mark := generate(t, ws, tid, model, "ct-turnfinalize-tool")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.line("finished tool turn")
		finished(mark, tid, id)
	}

	// 3. Reasoning, then text.
	{
		tid := newThread()
		llm.On(tfStream("ct-turnfinalize-think"), mockllm.Reply{Reasoning: "pondering the finalize", Text: "ct-turnfinalize thought", ChunkSize: 6,
			Usage: &mockllm.Usage{Input: 64, Output: 12, Reasoning: 6}})
		mark := generate(t, ws, tid, model, "ct-turnfinalize-think")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.line("finished reasoning")
		finished(mark, tid, id)
	}

	// 4. A stopped turn: no finalize write, in any mode.
	var stopped string
	{
		tid := newThread()
		stopped = tid
		llm.On(tfStream("ct-turnfinalize-stop"), mockllm.Reply{Text: "ct-turnfinalize held END4", Hold: true})
		mark := generate(t, ws, tid, model, "ct-turnfinalize-stop")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.waitAppend(mark, tid, "END4")
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		r.settleStopped(smark, tid)
		r.line("stopped turn")
		r.project(mark, tid)
		_, meta := turnRowStored(t, db, id)
		r.line("  stored metadata " + turnFinalizeNorm(r.n.str(meta)))
	}

	goldenCompare(t, "turn-finalize-go.golden.txt", r.lines)

	if !b24HasLog(t) {
		return
	}
	log := b24Log(t)
	for _, tid := range done {
		has := strings.Contains(log, "[turn-finish] thread "+tid+": finalize of ")
		if has != turnFinalizeInGo() {
			t.Errorf("thread %s: Go wrote the finalize = %v, want %v (mode %s, ALMA_NODE_TURN_FINALIZE=%q)", tid, has, turnFinalizeInGo(), ctServer(), os.Getenv("ALMA_NODE_TURN_FINALIZE"))
		}
	}
	if strings.Contains(log, "[turn-finish] thread "+stopped+": finalize of ") {
		t.Errorf("thread %s: a stopped turn's finalize was written in Go", stopped)
	}
}
