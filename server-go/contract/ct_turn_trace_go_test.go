//go:build contract

package contract

import (
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turn-trace): a Go turn's agent_op_traces op and its step rows
// are Go's own (internal/turns/trace.go): Go starts the op, records each
// step, reads the turn-end reason (the last step's raw reason, else the
// trace's live reason) for finalizeTurn and stamps the terminal state. The
// rows and the message's turnEndReason must match in node, go and go-proxy
// mode and with ALMA_NODE_TURN_TRACE=1. The golden is recorded in node mode.
// The server log proves Go finalized: "[turn-finish] thread T: trace op O
// finalized in Go".

func turnTraceInGo() bool { return b24Turns() && os.Getenv("ALMA_NODE_TURN_TRACE") != "1" }

func TestCtTurnTraceGo(t *testing.T) {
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
	ns := func(v sql.NullString) string {
		if !v.Valid {
			return "null"
		}
		return r.n.str(v.String)
	}
	nf := func(v sql.NullFloat64) string {
		if !v.Valid {
			return "null"
		}
		return itoa(int(v.Float64))
	}
	op := func(id string, final bool) {
		opID := "op_" + id
		if final {
			eventually(t, 15*time.Second, "op "+opID+" final", func() bool {
				var st string
				return db.QueryRow(`SELECT status FROM agent_op_traces WHERE id = ?`, opID).Scan(&st) == nil && st != "running"
			})
		}
		var mid, tid, surface, status, reason, source, started, created, updated string
		var mdl, prov, norm, ended, errName, resp sql.NullString
		var steps, in, out, cached, cw, reasoning, total, cx, dur sql.NullFloat64
		if err := db.QueryRow(`SELECT message_id, thread_id, surface, model, provider_id, status, turn_end_reason, turn_end_reason_normalized,
			turn_end_reason_source, step_count, input_tokens, output_tokens, cached_input_tokens, cache_write_input_tokens, reasoning_tokens,
			total_tokens, context_tokens, duration_ms, error_name, provider_response_id, started_at, ended_at, created_at, updated_at
			FROM agent_op_traces WHERE id = ?`, opID).Scan(&mid, &tid, &surface, &mdl, &prov, &status, &reason, &norm, &source, &steps, &in, &out,
			&cached, &cw, &reasoning, &total, &cx, &dur, &errName, &resp, &started, &ended, &created, &updated); err != nil {
			t.Fatal(err)
		}
		r.line("  op message=" + r.n.str(mid) + " thread=" + r.n.str(tid) + " surface=" + surface + " model=" + ns(mdl) + " provider=" + ns(prov))
		r.line("  op status=" + status + " reason=" + reason + " normalized=" + ns(norm) + " source=" + source + " error=" + ns(errName))
		r.line("  op steps=" + nf(steps) + " in=" + nf(in) + " out=" + nf(out) + " cached=" + nf(cached) + " cacheWrite=" + nf(cw) +
			" reasoning=" + nf(reasoning) + " total=" + nf(total) + " context=" + nf(cx) + " responseId=" + boolStr(resp.Valid && resp.String != ""))
		r.line("  op times ISO: " + boolStr(turnUsageISO.MatchString(started) && turnUsageISO.MatchString(created) && turnUsageISO.MatchString(updated)) +
			", ended: " + boolStr(ended.Valid && turnUsageISO.MatchString(ended.String)) + ", ended after start: " + boolStr(ended.String >= started) +
			", duration>=0: " + boolStr(dur.Valid && dur.Float64 >= 0) + ", created=started: " + boolStr(created == started))
		rows, err := db.Query(`SELECT id, op_id, message_id, thread_id, seq, step_number, step_type, raw_finish_reason, finish_reason,
			input_tokens, output_tokens, cached_input_tokens, cache_write_input_tokens, reasoning_tokens, total_tokens, tool_call_count,
			tool_names, text_preview, warnings, provider_response_id, duration_ms, created_at FROM agent_op_trace_steps WHERE op_id = ? ORDER BY seq`, opID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var sid, sop, smid, stid, typ, screated string
			var seq, num, sin, sout, scached, scw, sreason, stotal, calls, sdur sql.NullFloat64
			var raw, fin, names, preview, warns, sresp sql.NullString
			if err := rows.Scan(&sid, &sop, &smid, &stid, &seq, &num, &typ, &raw, &fin, &sin, &sout, &scached, &scw, &sreason, &stotal, &calls,
				&names, &preview, &warns, &sresp, &sdur, &screated); err != nil {
				t.Fatal(err)
			}
			r.line("  step " + nf(seq) + " id=op+seq: " + boolStr(sid == opID+"__"+nf(seq)) + " ids: " + boolStr(sop == opID && smid == mid && stid == tid) +
				" number=" + nf(num) + " type=" + typ + " raw=" + ns(raw) + " finish=" + ns(fin))
			r.line("  step " + nf(seq) + " in=" + nf(sin) + " out=" + nf(sout) + " cached=" + nf(scached) + " cacheWrite=" + nf(scw) + " reasoning=" +
				nf(sreason) + " total=" + nf(stotal) + " calls=" + nf(calls) + " names=" + ns(names) + " preview=" + ns(preview) + " warnings=" + ns(warns) +
				" responseId=" + boolStr(sresp.Valid && sresp.String != "") + " duration>=0: " + boolStr(sdur.Float64 >= 0) +
				" created ISO: " + boolStr(turnUsageISO.MatchString(screated)))
		}
		var meta sql.NullString
		if err := db.QueryRow(`SELECT json_extract(metadata, '$.turnEndReason') FROM chat_messages WHERE id = ?`, id).Scan(&meta); err != nil {
			t.Fatal(err)
		}
		r.line("  message turnEndReason=" + ns(meta))
	}

	// 1. A finished text turn whose provider names its own reason.
	{
		tid := newThread()
		llm.On(tfStream("ct-turntrace-text"), mockllm.Reply{Text: "ct-turntrace reply", FinishReason: "eos",
			Usage: &mockllm.Usage{Input: 120, Output: 30, Reasoning: 7, CachedInput: 40}})
		mark := generate(t, ws, tid, model, "ct-turntrace-text")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.line("finished text")
		op(id, true)
		done = append(done, tid)
	}

	// 2. A finished tool turn: two steps.
	{
		tid := newThread()
		llm.On(func(rq *mockllm.Request) bool { return rq.Stream && rq.HasToolResult("call_ct_turntrace") },
			mockllm.Reply{Text: "ct-turntrace after the tool", Usage: &mockllm.Usage{Input: 200, Output: 11}})
		llm.Once(tfStream("ct-turntrace-tool"), mockllm.Reply{ToolCalls: []mockllm.ToolCall{{ID: "call_ct_turntrace", Name: "Bash",
			Args: string(mustJSON(map[string]any{"command": "printf ok", "description": "ct turntrace"}))}}, Usage: &mockllm.Usage{Input: 150, Output: 9}})
		mark := generate(t, ws, tid, model, "ct-turntrace-tool")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.line("finished tool turn")
		op(id, true)
		done = append(done, tid)
	}

	// 2b. A stream that ends with no finish chunk: no raw reason on the last
	// step, so the turn-end reason comes from the trace.
	{
		tid := newThread()
		llm.On(tfStream("ct-turntrace-trunc"), mockllm.Reply{Text: "ct-turntrace cut short", Truncate: true})
		mark := generate(t, ws, tid, model, "ct-turntrace-trunc")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.line("truncated stream")
		op(id, true)
		done = append(done, tid)
	}

	// 3. A stopped turn: Node's stop release stamps it aborted.
	{
		tid := newThread()
		llm.On(tfStream("ct-turntrace-stop"), mockllm.Reply{Text: "ct-turntrace held END3", Hold: true})
		mark := generate(t, ws, tid, model, "ct-turntrace-stop")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.waitAppend(mark, tid, "END3")
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		r.settleStopped(smark, tid)
		r.line("stopped turn")
		op(id, true)
	}

	goldenCompare(t, "turn-trace-go.golden.txt", r.lines)

	if !b24HasLog(t) {
		return
	}
	log := b24Log(t)
	for _, tid := range done {
		has := strings.Contains(log, "[turn-finish] thread "+tid+": trace op ")
		if has != turnTraceInGo() {
			t.Errorf("thread %s: Go finalized the trace op = %v, want %v (mode %s, ALMA_NODE_TURN_TRACE=%q)", tid, has, turnTraceInGo(), ctServer(), os.Getenv("ALMA_NODE_TURN_TRACE"))
		}
	}
}
