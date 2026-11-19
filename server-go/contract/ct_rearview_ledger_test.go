//go:build contract

package contract

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(rearview ledger): the Go server owns the rearview ledger — the
// open chains, the count and the files — and electron/rearview.ts forwards
// the marks of Node's turns and subagents there; Go's support sessions mark
// it directly (TestCtSupportB75). These turns leave chains behind: a plain
// reply, tool calls, a turn whose provider fails followed by another on
// its thread, and a Task subagent running a tool. The lines each leaves (chain, mark, whose thread), the count's and
// the stats' growth are recorded in node mode.
// contract/testdata/rearview-ledger.golden.txt:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestRearviewLedger sh scripts/contract.sh node
//	CT_RUN=TestRearviewLedger sh scripts/contract.sh go
//	ALMA_NODE_REARVIEW_LEDGER=1 CT_RUN=TestRearviewLedger sh scripts/contract.sh go
func TestRearviewLedger(t *testing.T) {
	c := newClient(t)
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")

	status := func() map[string]any { return c.get("/api/rearview/status").Want(200).Obj() }
	stats := func() map[string]any { return c.get("/api/rearview/stats").Want(200).Obj() }
	before, statsBefore := status(), stats()

	owner := map[string]string{}
	var tid string
	turn := func(label, text string, setup func(tag string)) {
		t.Helper()
		tag := uniq("ct-rvl")
		setup(tag)
		if label != "failing, then again" {
			tid = str(ctThread(t, c, map[string]any{"model": model})["id"])
			owner[tid] = label
		}
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, text+" "+tag), tid)
		if label != "failing" && indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", label, evTypes(evs))
		}
	}
	isTurn := func(tag string) func(r *mockllm.Request) bool {
		return func(r *mockllm.Request) bool { return r.Stream && bytes.Contains(r.Body, []byte(tag)) }
	}

	turn("plain", "rearview plain", func(tag string) {
		llm.On(isTurn(tag), mockllm.Reply{Text: "plain done"})
	})
	turn("tools", "rearview tools", func(tag string) {
		llm.On(func(r *mockllm.Request) bool { return isTurn(tag)(r) && r.HasToolResult("call_rv_out") }, mockllm.Reply{Text: "tools done"})
		llm.Once(func(r *mockllm.Request) bool { return isTurn(tag)(r) && r.HasToolResult("call_rv_bash") }, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: "call_rv_out", Name: "TaskOutput", Args: `{"task_id":"nope-` + tag + `"}`}},
		})
		llm.Once(isTurn(tag), mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: "call_rv_bash", Name: "Bash", Args: `{"command":"echo ` + tag + `","description":"contract test"}`}},
		})
	})
	turn("failing", "rearview failing", func(tag string) {
		llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) },
			mockllm.Reply{Status: 400, ErrorMessage: "ct rearview bad request"})
	})
	// The failed turn's chain stays open; the next turn on the thread closes it.
	turn("failing, then again", "rearview again", func(tag string) {
		llm.On(isTurn(tag), mockllm.Reply{Text: "again done"})
	})
	turn("task", "rearview task", func(tag string) {
		subPrompt := "SUBTASK " + tag
		isParent := func(r *mockllm.Request) bool { return bytes.Contains(r.Body, []byte("rearview task "+tag)) }
		isSub := func(r *mockllm.Request) bool {
			return r.Stream && bytes.Contains(r.Body, []byte(subPrompt)) && !isParent(r)
		}
		llm.On(func(r *mockllm.Request) bool { return isSub(r) && r.HasToolResult("call_rv_sub") }, mockllm.Reply{Text: "SUBRESULT " + tag})
		llm.Once(isSub, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: "call_rv_sub", Name: "Bash", Args: `{"command":"echo ` + tag + `-sub","description":"contract test"}`}},
		})
		llm.On(func(r *mockllm.Request) bool { return r.Stream && isParent(r) && r.HasToolResult("call_rv_task") }, mockllm.Reply{Text: "task done"})
		llm.Once(func(r *mockllm.Request) bool { return r.Stream && isParent(r) }, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: "call_rv_task", Name: "Task", Args: `{"description":"contract subtask","prompt":"` + subPrompt + `","subagent_type":"general-purpose"}`}},
		})
	})

	// The lines these turns left: the count's growth, oldest first.
	var grown float64
	eventually(t, 10*time.Second, "the turns' rearview lines", func() bool {
		grown = status()["count"].(float64) - before["count"].(float64)
		return grown >= 4
	})
	time.Sleep(time.Second) // a late close would still count
	after := status()
	grown = after["count"].(float64) - before["count"].(float64)
	var lines []string
	lines = append(lines, fmt.Sprintf("count grew by %v; pendingMilestoneAck=%T nextMilestone=%T", grown, after["pendingMilestoneAck"], after["nextMilestone"]))
	ents := c.get(fmt.Sprintf("/api/rearview/entries?limit=%d", int(grown))).Want(200).Obj()["entries"].([]any)
	for i := len(ents) - 1; i >= 0; i-- {
		e := ents[i].(map[string]any)
		who := "none"
		if tid, ok := dig(e, "x", "threadId").(string); ok {
			who = owner[tid]
			if who == "" {
				who = "other"
			}
		}
		keys := make([]string, 0, len(e))
		for k := range e {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		ok := strings.HasPrefix(str(e["i"]), "rv_") && len(str(e["t"])) == 17
		lines = append(lines, fmt.Sprintf("line %s %s thread=%s keys=%s id/time ok=%v", str(e["c"]), str(e["m"]), who, strings.Join(keys, ","), ok))
		// entry/:id answers the same line.
		if got := c.get("/api/rearview/entry/" + esc(str(e["i"]))).Want(200).Obj(); got["c"] != e["c"] {
			lines = append(lines, "entry/:id differs: "+str(got["c"]))
		}
	}
	// What stats added up.
	st := stats()
	lines = append(lines, fmt.Sprintf("stats total grew by %v", st["total"].(float64)-statsBefore["total"].(float64)))
	for _, m := range []string{"✓", "!", "?"} {
		lines = append(lines, fmt.Sprintf("stats byMark %s grew by %v", m, dig(st, "byMark", m).(float64)-dig(statsBefore, "byMark", m).(float64)))
	}
	var ws []string
	for w, n := range st["byWaypoint"].(map[string]any) {
		was, _ := dig(statsBefore, "byWaypoint", w).(float64)
		if d := n.(float64) - was; d != 0 {
			ws = append(ws, fmt.Sprintf("%s+%v", w, d))
		}
	}
	sort.Strings(ws)
	lines = append(lines, "stats byWaypoint grew "+strings.Join(ws, " "))
	// The ack lands before the next read.
	c.post("/api/rearview/ack", map[string]any{}).Want(200)
	lines = append(lines, fmt.Sprintf("after ack pendingMilestoneAck=%v", status()["pendingMilestoneAck"]))
	goldenCompare(t, "rearview-ledger.golden.txt", lines)

	if b24HasLog(t) {
		log := b24Log(t)
		owned := strings.Contains(log, "[Rearview] the ledger is Go's")
		failed := strings.Count(log[from:], "[Rearview] Go ledger")
		off := os.Getenv("ALMA_NODE_REARVIEW_LEDGER") == "1"
		goMode := ctServer() == "go"
		t.Logf("ledger owned by Go: %v; failed forwards: %d", owned, failed)
		if goMode && !off && (!owned || failed != 0) {
			t.Errorf("go mode: ledger owned by Go=%v (want true), %d failed forwards", owned, failed)
		}
		if goMode && off && owned {
			t.Errorf("kill switch: the ledger is Go's")
		}
	}
}
