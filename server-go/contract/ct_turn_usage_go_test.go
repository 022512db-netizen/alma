//go:build contract

package contract

import (
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turn-finish): a Go turn's usage_records row is Go's own
// (internal/turns/usagerecord.go). finalizeTurn's deferred saveUsageRecord
// is skipped for it, and the row must be byte-identical in node, go and
// go-proxy mode and with ALMA_NODE_USAGE_RECORD=1, but for a turn of several
// requests, whose counts Go sums; a stopped turn writes none. The golden is recorded in node mode. The server log proves Go wrote:
// "[turn-finish] thread T: usage record R written in Go".

func turnUsageInGo() bool { return b24Turns() && os.Getenv("ALMA_NODE_USAGE_RECORD") != "1" }

var turnUsageISO = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

func TestCtTurnUsageGo(t *testing.T) {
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
	count := func(id string) int {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM usage_records WHERE message_id = ?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	record := func(id string) {
		eventually(t, 15*time.Second, "usage row for "+id, func() bool { return count(id) == 1 })
		var rid, mid, tid, mdl, prov, date, ts, created string
		var in, out, cached, cw, reasoning, total sql.NullFloat64
		var typ string
		if err := db.QueryRow(`SELECT id, message_id, thread_id, model, provider_id, date, input_tokens, output_tokens,
			cached_input_tokens, cache_write_input_tokens, reasoning_tokens, total_tokens, timestamp, created_at,
			typeof(input_tokens) || ',' || typeof(total_tokens) || ',' || typeof(cache_write_input_tokens)
			FROM usage_records WHERE message_id = ?`, id).Scan(&rid, &mid, &tid, &mdl, &prov, &date, &in, &out, &cached, &cw, &reasoning, &total, &ts, &created, &typ); err != nil {
			t.Fatal(err)
		}
		var rowTS string
		if err := db.QueryRow(`SELECT timestamp FROM chat_messages WHERE id = ?`, id).Scan(&rowTS); err != nil {
			t.Fatal(err)
		}
		f := func(v sql.NullFloat64) string {
			if !v.Valid {
				return "null"
			}
			return itoa(int(v.Float64))
		}
		r.line("  usage id=" + r.n.str(rid) + " message=" + r.n.str(mid) + " thread=" + r.n.str(tid) + " model=" + r.n.str(mdl) + " provider=" + r.n.str(prov))
		r.line("  usage in=" + f(in) + " out=" + f(out) + " cached=" + f(cached) + " cacheWrite=" + f(cw) + " reasoning=" + f(reasoning) + " total=" + f(total) + " types=" + typ)
		r.line("  usage timestamp is the row's: " + boolStr(ts == rowTS && ts != "") + ", date is its day: " + boolStr(strings.HasPrefix(ts, date+"T")) +
			", created_at ISO: " + boolStr(turnUsageISO.MatchString(created)))
	}

	// 1. A finished text turn with every count the provider reports.
	{
		tid := newThread()
		llm.On(tfStream("ct-turnusage-text"), mockllm.Reply{Text: "ct-turnusage reply", Usage: &mockllm.Usage{Input: 120, Output: 30, Reasoning: 7, CachedInput: 40}})
		mark := generate(t, ws, tid, model, "ct-turnusage-text")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.line("finished text")
		record(id)
		done = append(done, tid)
	}

	// 2. A finished tool turn: two steps, the usage finalize reads.
	{
		tid := newThread()
		llm.On(func(rq *mockllm.Request) bool { return rq.Stream && rq.HasToolResult("call_ct_turnusage") },
			mockllm.Reply{Text: "ct-turnusage after the tool", Usage: &mockllm.Usage{Input: 200, Output: 11}})
		llm.Once(tfStream("ct-turnusage-tool"), mockllm.Reply{ToolCalls: []mockllm.ToolCall{{ID: "call_ct_turnusage", Name: "Bash",
			Args: string(mustJSON(map[string]any{"command": "printf ok", "description": "ct turnusage"}))}}, Usage: &mockllm.Usage{Input: 150, Output: 9}})
		mark := generate(t, ws, tid, model, "ct-turnusage-tool")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.line("finished tool turn")
		record(id)
		if turnUsageInGo() {
			// Go counts both requests, 150+200 and 9+11 (postmortem/413);
			// Node, which recorded the golden, the last one only.
			i := len(r.lines) - 2
			want := "  usage in=350 out=20 cached=0 cacheWrite=0 reasoning=0 total=370 "
			if !strings.HasPrefix(r.lines[i], want) {
				t.Errorf("tool turn: %s\nwant %s…", r.lines[i], want)
			}
			r.lines[i] = strings.NewReplacer("in=350", "in=200", "out=20", "out=11", "total=370", "total=211").Replace(r.lines[i])
		}
		done = append(done, tid)
	}

	// 3. A stopped turn: finalize does not run, and no row is written.
	{
		tid := newThread()
		llm.On(tfStream("ct-turnusage-stop"), mockllm.Reply{Text: "ct-turnusage held END3", Hold: true})
		mark := generate(t, ws, tid, model, "ct-turnusage-stop")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.waitAppend(mark, tid, "END3")
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		r.settleStopped(smark, tid)
		<-time.After(2 * time.Second)
		r.line("stopped turn")
		r.line("  usage rows " + itoa(count(id)))
	}

	goldenCompare(t, "turn-usage-go.golden.txt", r.lines)

	if !b24HasLog(t) {
		return
	}
	log := b24Log(t)
	for _, tid := range done {
		has := strings.Contains(log, "[turn-finish] thread "+tid+": usage record ")
		if has != turnUsageInGo() {
			t.Errorf("thread %s: Go wrote the usage record = %v, want %v (mode %s, ALMA_NODE_USAGE_RECORD=%q)", tid, has, turnUsageInGo(), ctServer(), os.Getenv("ALMA_NODE_USAGE_RECORD"))
		}
	}
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
