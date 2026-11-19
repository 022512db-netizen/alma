//go:build contract

package contract

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turn error trace): a failed Go turn's agent_op_traces error
// (agentTracingService.recordError's error_name / error_message: the name,
// the message and its cause chain) is written by Go from the TurnError it
// sends /turn/trace; Node keeps the context-window rejection ledger. The rows
// must match in node, go and go-proxy mode, with ALMA_NODE_TURN_ERROR_TRACE=1
// and with ALMA_NODE_TURN_TRACE=1. contract/testdata/turn-error-trace.golden.txt
// is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtTurnErrorTrace sh server-go/scripts/contract.sh node
//	CT_RUN=TestCtTurnErrorTrace sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_ERROR_TRACE=1 CT_RUN=TestCtTurnErrorTrace sh server-go/scripts/contract.sh go
//
// The server log proves Go wrote it: "[Trace] op O: error recorded in Go".
func turnErrorTraceInGo() bool {
	return turnTraceInGo() && os.Getenv("ALMA_NODE_TURN_ERROR_TRACE") != "1"
}

func TestCtTurnErrorTrace(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	llm := ctLLM(t)
	ws := wsDial(t, "/ws/threads")
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	var lines []string
	threadOps := map[string][]string{}
	var tids []string
	for _, tc := range []struct {
		label  string
		format string
		reply  mockllm.Reply
	}{
		// The chat stream's error chunk: a plain object in Node.
		{"chat in-stream error", "openai-chat", mockllm.Reply{Text: "ct-errtrace half way", StreamError: "ct-errtrace upstream blew up mid-stream"}},
		// response.failed: the Responses model's own error.
		{"responses in-stream error", "openai-responses", mockllm.Reply{Text: "ct-errtrace half way", StreamError: "ct-errtrace responses failed mid-stream"}},
	} {
		model := b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": tc.format}, nil)
		tag := uniq("ct-errtrace")
		llm.On(tfStream(tag), tc.reply)
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		tids = append(tids, tid)
		evs := turnEvents(t, ws, generate(t, ws, tid, model, tag), tid)
		lines = append(lines, fmt.Sprintf("%s: generation_error=%v", tc.label, indexOf(evs, 0, isType("generation_error")) >= 0))
		eventually(t, 15*time.Second, tc.label+" ops final", func() bool {
			var n int
			return db.QueryRow(`SELECT COUNT(*) FROM agent_op_traces WHERE thread_id = ? AND status = 'running'`, tid).Scan(&n) == nil && n == 0
		})
		rows, err := db.Query(`SELECT id, status, error_name, error_message FROM agent_op_traces WHERE thread_id = ? ORDER BY started_at, id`, tid)
		if err != nil {
			t.Fatal(err)
		}
		// Every attempt of the retry shell is an op; print each distinct row once.
		n, seen := 0, map[string]int{}
		var order []string
		for rows.Next() {
			var id, status string
			var name, msg sql.NullString
			if err := rows.Scan(&id, &status, &name, &msg); err != nil {
				t.Fatal(err)
			}
			ns := func(v sql.NullString) string {
				if !v.Valid {
					return "null"
				}
				return strings.ReplaceAll(v.String, tag, "TAG")
			}
			row := "status=" + status + " error_name=" + ns(name) + " error_message=" + ns(msg)
			if _, ok := seen[row]; !ok {
				order = append(order, row)
			}
			seen[row]++
			threadOps[tid] = append(threadOps[tid], id)
			n++
		}
		rows.Close()
		for _, row := range order {
			lines = append(lines, fmt.Sprintf("%s ops x%d %s", tc.label, seen[row], row))
		}
		lines = append(lines, fmt.Sprintf("%s ops=%d", tc.label, n))
	}
	goldenCompare(t, "turn-error-trace.golden.txt", lines)

	if !b24HasLog(t) {
		return
	}
	log := b24Log(t)[from:]
	for _, tid := range tids {
		inGo := 0
		for _, id := range threadOps[tid] {
			if strings.Contains(log, "[Trace] op "+id+": error recorded in Go") {
				inGo++
			}
		}
		t.Logf("thread %s: %d of %d ops' errors recorded in Go", tid, inGo, len(threadOps[tid]))
		if turnErrorTraceInGo() && inGo == 0 {
			t.Errorf("thread %s: no op's error recorded in Go (mode %s)", tid, ctServer())
		}
		if !turnErrorTraceInGo() && inGo != 0 {
			t.Errorf("thread %s: %d ops' errors recorded in Go (mode %s, ALMA_NODE_TURN_ERROR_TRACE=%q, ALMA_NODE_TURN_TRACE=%q)", tid, inGo,
				ctServer(), os.Getenv("ALMA_NODE_TURN_ERROR_TRACE"), os.Getenv("ALMA_NODE_TURN_TRACE"))
		}
	}
}
