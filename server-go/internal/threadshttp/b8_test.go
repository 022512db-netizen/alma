package threadshttp

import (
	"database/sql"
	"math"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const b8Schema = `
CREATE TABLE agent_missions (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, root_message_id TEXT NOT NULL, title TEXT NOT NULL,
 objective TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'running', shared_summary TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
 harness_mode TEXT, spec_artifact_path TEXT, max_iterations INTEGER, current_phase TEXT, current_sprint_id TEXT);
CREATE TABLE mission_sprints (id TEXT PRIMARY KEY, mission_id TEXT NOT NULL, sprint_number INTEGER NOT NULL, title TEXT NOT NULL,
 description TEXT NOT NULL, agent_id TEXT, status TEXT NOT NULL DEFAULT 'pending', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE sprint_contracts (id TEXT PRIMARY KEY, sprint_id TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1, criteria TEXT NOT NULL,
 negotiation_log TEXT, status TEXT NOT NULL DEFAULT 'draft', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE sprint_evaluations (id TEXT PRIMARY KEY, sprint_id TEXT NOT NULL, contract_id TEXT NOT NULL, attempt_number INTEGER NOT NULL,
 generator_run_id TEXT, evaluator_run_id TEXT, grades TEXT NOT NULL, overall_passed INTEGER NOT NULL DEFAULT 0, feedback_summary TEXT,
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE thread_diff_stats_cache (id TEXT PRIMARY KEY, thread_updated_at TEXT NOT NULL, additions INTEGER NOT NULL DEFAULT 0,
 deletions INTEGER NOT NULL DEFAULT 0, files_changed INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE agent_op_traces (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL, surface TEXT NOT NULL DEFAULT 'chat',
 model TEXT, provider_id TEXT, status TEXT NOT NULL DEFAULT 'running', turn_end_reason TEXT NOT NULL DEFAULT 'unrecorded',
 turn_end_reason_normalized TEXT, turn_end_reason_source TEXT NOT NULL DEFAULT 'pending', step_count INTEGER NOT NULL DEFAULT 0,
 input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0, cached_input_tokens INTEGER NOT NULL DEFAULT 0,
 cache_write_input_tokens INTEGER NOT NULL DEFAULT 0, reasoning_tokens INTEGER NOT NULL DEFAULT 0, total_tokens INTEGER NOT NULL DEFAULT 0,
 context_tokens INTEGER NOT NULL DEFAULT 0, duration_ms INTEGER NOT NULL DEFAULT 0, error_name TEXT, error_message TEXT,
 provider_response_id TEXT, metadata TEXT, started_at TEXT NOT NULL, ended_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE agent_op_trace_steps (id TEXT PRIMARY KEY, op_id TEXT NOT NULL, message_id TEXT NOT NULL, thread_id TEXT NOT NULL,
 seq INTEGER NOT NULL, step_number INTEGER NOT NULL, step_type TEXT NOT NULL, raw_finish_reason TEXT, finish_reason TEXT,
 input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0, cached_input_tokens INTEGER NOT NULL DEFAULT 0,
 cache_write_input_tokens INTEGER NOT NULL DEFAULT 0, reasoning_tokens INTEGER NOT NULL DEFAULT 0, total_tokens INTEGER NOT NULL DEFAULT 0,
 tool_call_count INTEGER NOT NULL DEFAULT 0, tool_names TEXT, text_preview TEXT, warnings TEXT, provider_response_id TEXT,
 duration_ms INTEGER NOT NULL DEFAULT 0, metadata TEXT, created_at TEXT NOT NULL);
`

func setupB8(t *testing.T) (*sql.DB, *router.Registry) {
	t.Helper()
	db, reg, log := setup(t)
	exec(t, db, b8Schema)
	t.Cleanup(func() {
		if len(*log) != 0 {
			t.Errorf("B8 routes broadcast: %v", *log)
		}
	})
	return db, reg
}

func toolMsg(t *testing.T, db *sql.DB, id, threadID, stamp, msg string) {
	t.Helper()
	exec(t, db, `INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, threadID, msg, stamp, stamp, stamp)
}

func js(v any) string { return string(jsonx.Marshal(v)) }

func TestGoalLoop(t *testing.T) {
	db, reg := setupB8(t)
	thread(t, db, "a", "a", `{"goal":{"condition":"c","achievedAt":"x"},"loop":{"prompt":"p"}}`)
	thread(t, db, "b", "b", `{"goal":{"condition":1},"loop":"str"}`)
	thread(t, db, "c", "c", `[]`)
	cases := map[string]string{
		"/api/threads/a/goal":    `{"goal":{"condition":"c","achievedAt":"x"},"active":false}`,
		"/api/threads/a/loop":    `{"loop":{"prompt":"p"},"active":true}`,
		"/api/threads/b/goal":    `{"goal":null,"active":false}`,
		"/api/threads/b/loop":    `{"loop":null,"active":false}`,
		"/api/threads/c/goal":    `{"goal":null,"active":false}`,
		"/api/threads/none/loop": `{"loop":null,"active":false}`,
	}
	for target, want := range cases {
		if got := js(routetest.Want(t, reg, "GET", target, "", 200)); got != want {
			t.Errorf("%s = %s, want %s", target, got, want)
		}
	}
}

func TestHarness(t *testing.T) {
	db, reg := setupB8(t)
	if e := routetest.Obj(t, reg, "GET", "/api/threads/t/missions/m/harness", "", 404); e.Val("error") != "Mission not found" {
		t.Fatal(js(e))
	}
	exec(t, db, `INSERT INTO agent_missions (id, thread_id, root_message_id, title, objective, created_at, updated_at, harness_mode, max_iterations)
		VALUES ('m', 't', 'r', 'T', 'O', ?, ?, 'sprint', 3)`, ts, ts)
	got := js(routetest.Want(t, reg, "GET", "/api/threads/t/missions/m/harness", "", 200))
	want := `{"missionId":"m","harnessMode":"sprint","currentPhase":null,"currentSprintId":null,"maxIterations":3,"specArtifactPath":null,"status":"running","sprints":[],"contracts":[],"evaluations":[]}`
	if got != want {
		t.Fatalf("empty = %s", got)
	}
	exec(t, db, `INSERT INTO mission_sprints VALUES ('s2', 'm', 2, 'two', 'd', NULL, 'pending', ?, ?), ('s1', 'm', 1, 'one', 'd', 'ag', 'done', ?, ?), ('sx', 'other', 1, 'x', 'd', NULL, 'pending', ?, ?)`, ts, ts, ts, ts, ts, ts)
	exec(t, db, `INSERT INTO sprint_contracts VALUES ('c2', 's2', 1, '["b"]', NULL, 'draft', '2026-01-02T00:00:00.000Z', ?), ('c1', 's1', 2, '["a"]', '[{"x":1}]', 'agreed', ?, ?), ('cx', 'sx', 1, '[]', NULL, 'draft', ?, ?)`, ts, ts, ts, ts, ts)
	exec(t, db, `INSERT INTO sprint_evaluations VALUES ('e2', 's1', 'c1', 2, NULL, NULL, '{}', 1, 'ok', ?, ?), ('e1', 's1', 'c1', 1, 'g', 'v', '{"a":1}', 0, NULL, ?, ?)`, ts, ts, ts, ts)
	o := routetest.Obj(t, reg, "GET", "/api/threads/t/missions/m/harness", "", 200)
	ids := func(k string) string {
		var out []string
		for _, x := range o.Val(k).([]any) {
			out = append(out, x.(*jsonx.Object).Val("id").(string))
		}
		return strings.Join(out, ",")
	}
	if ids("sprints") != "s1,s2" || ids("contracts") != "c1,c2" || ids("evaluations") != "e1,e2" {
		t.Fatalf("harness = %s", js(o))
	}
	if got := js(o.Val("contracts").([]any)[0]); got != `{"id":"c1","sprintId":"s1","version":2,"criteria":["a"],"negotiationLog":[{"x":1}],"status":"agreed","createdAt":"`+ts+`","updatedAt":"`+ts+`"}` {
		t.Fatalf("contract = %s", got)
	}
	if got := js(o.Val("evaluations").([]any)[0]); got != `{"id":"e1","sprintId":"s1","contractId":"c1","attemptNumber":1,"generatorRunId":"g","evaluatorRunId":"v","grades":{"a":1},"overallPassed":0,"feedbackSummary":null,"createdAt":"`+ts+`","updatedAt":"`+ts+`"}` {
		t.Fatalf("evaluation = %s", got)
	}
}

func TestJSReplace(t *testing.T) {
	cases := []struct{ s, pat, rep, want string }{
		{"abcabc", "b", "X", "aXcabc"},
		{"abc", "b", "[$&]", "a[b]c"},
		{"abc", "b", "[$`|$']", "a[a|c]c"},
		{"abc", "b", "$$1$1$<n>$", "a$1$1$<n>$c"},
		{"abc", "", "X", "Xabc"},
		{"abc", "z", "X", "abc"},
	}
	for _, c := range cases {
		if got := jsReplaceFirst(c.s, c.pat, c.rep); got != c.want {
			t.Errorf("%q.replace(%q, %q) = %q, want %q", c.s, c.pat, c.rep, got, c.want)
		}
	}
	if got, ok := jsSplitJoin("abc", "", "-"); !ok || got != "a-b-c" {
		t.Errorf("split('') = %q", got)
	}
	if got, ok := jsSplitJoin("", "", "-"); !ok || got != "" {
		t.Errorf("''.split('') = %q", got)
	}
	if _, ok := jsSplitJoin("a😀", "", "-"); ok {
		t.Error("split('') across a surrogate pair should refuse")
	}
	if got, _ := jsSplitJoin("aXbXc", "X", "$&"); got != "a$&b$&c" {
		t.Errorf("join keeps $ literal: %q", got)
	}
}

func TestFileWrites(t *testing.T) {
	db, reg := setupB8(t)
	thread(t, db, "t", "t", `{}`)
	toolMsg(t, db, "m1", "t", "2026-01-01T00:00:01.000Z", `{"parts":[
		{"type":"tool-Write","state":"done","toolCallId":"w1","input":{"file_path":"/f","content":"hé\nx"}},
		{"type":"tool-Edit","state":"input-available","input":{"file_path":"/f","old_string":"x","new_string":"[$&$']"}},
		{"type":"tool-Write","state":"output-available","toolCallId":"w2","input":{"file_path":"/f","content":"new"},"output":{"bytes_written":null}},
		{"type":"tool-Write","state":"streaming","input":{"file_path":"/g","content":"c"}},
		"str", 3, [1]]}`)
	toolMsg(t, db, "m0", "t", "2026-01-01T00:00:00.000Z", `{"parts":[
		{"type":"tool-Edit","state":"done","toolCallId":"e0","input":{"file_path":"/f","old_string":"","new_string":"","replace_all":"yes"}},
		{"type":"tool-Write","state":"done","toolCallId":"w0","input":{"file_path":"/h","content":"z"},"output":{"bytes_written":99}}]}`)
	toolMsg(t, db, "m2", "t", "2026-01-01T00:00:02.000Z", `{"parts":"tool-Write"}`)
	toolMsg(t, db, "m3", "t", "2026-01-01T00:00:03.000Z", `{"role":"assistant","text":"tool-Edit"}`)
	got := js(routetest.Want(t, reg, "GET", "/api/threads/t/file-writes", "", 200))
	want := `{"fileWrites":[` +
		`{"type":"edit","filePath":"/f","oldString":"","newString":"","replaceAll":"yes","toolCallId":"e0","messageId":"m0","timestamp":"2026-01-01T00:00:00.000Z"},` +
		`{"type":"write","filePath":"/h","content":"z","bytesWritten":99,"toolCallId":"w0","messageId":"m0","timestamp":"2026-01-01T00:00:00.000Z"},` +
		`{"type":"write","filePath":"/f","content":"hé\nx","bytesWritten":5,"toolCallId":"w1","messageId":"m1","timestamp":"2026-01-01T00:00:01.000Z"},` +
		`{"type":"edit","filePath":"/f","oldString":"x","newString":"[$&$']","replaceAll":false,"messageId":"m1","timestamp":"2026-01-01T00:00:01.000Z"},` +
		`{"type":"write","filePath":"/f","content":"new","bytesWritten":3,"toolCallId":"w2","messageId":"m1","timestamp":"2026-01-01T00:00:01.000Z","previousContent":"hé\n[x]"}]}`
	if got != want {
		t.Fatalf("file-writes =\n%s\nwant\n%s", got, want)
	}

	for _, msg := range []string{
		`{"parts":[null,"tool-Write"]}`,
		`{"parts":{"a":"tool-Edit"}}`,
		`{"parts":[{"type":"tool-Write","state":"done","input":{"file_path":"/f","content":5}}]}`,
		`{"parts":[{"type":"tool-Edit","state":"done","input":{"file_path":"/f","old_string":null,"new_string":"x"}}]}`,
		`{"parts":[{"type":"tool-Write","state":"done","input":{"file_path":"/f","content":"\ud800"}}]}`,
	} {
		db, reg := setupB8(t)
		thread(t, db, "t", "t", `{}`)
		toolMsg(t, db, "m", "t", ts, msg)
		isDefer(t, reg, "GET", "/api/threads/t/file-writes", "")
		isDefer(t, reg, "GET", "/api/threads/t/diff-stats", "")
	}

	// Two changes with a non-ISO timestamp: localeCompare order is not ported.
	db2, reg2 := setupB8(t)
	thread(t, db2, "t", "t", `{}`)
	w := `{"parts":[{"type":"tool-Write","state":"done","input":{"file_path":"/f","content":"a"}}]}`
	toolMsg(t, db2, "a", "t", "1", w)
	toolMsg(t, db2, "b", "t", "B", w)
	isDefer(t, reg2, "GET", "/api/threads/t/file-writes", "")

	// replace_all over an empty old string with a surrogate pair tracked.
	db3, reg3 := setupB8(t)
	thread(t, db3, "t", "t", `{}`)
	toolMsg(t, db3, "a", "t", ts, `{"parts":[{"type":"tool-Write","state":"done","input":{"file_path":"/f","content":"😀"}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"/f","old_string":"","new_string":"-","replace_all":true}}]}`)
	isDefer(t, reg3, "GET", "/api/threads/t/file-writes", "")
}

func TestDiffStats(t *testing.T) {
	db, reg := setupB8(t)
	if got := js(routetest.Want(t, reg, "GET", "/api/threads/none/diff-stats", "", 200)); got != `{"additions":0,"deletions":0,"filesChanged":0}` {
		t.Fatal(got)
	}
	thread(t, db, "t", "t", `{}`)
	toolMsg(t, db, "m", "t", ts, `{"parts":[
		{"type":"tool-Write","state":"done","input":{"file_path":"/a","content":"1\n2\n3"}},
		{"type":"tool-Write","state":"input-available","input":{"file_path":"/z","content":"1"}},
		{"type":"tool-Edit","state":"output-available","input":{"file_path":"/b","old_string":"x","new_string":"y\nz"}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"/b","old_string":"a\nb\nc","new_string":""}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"/c","old_string":"😀","new_string":"ab"}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"/c","old_string":"ab","new_string":"abc"}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"/c","old_string":"same","new_string":"same"}}]}`)
	// Write 3; Edit x→y,z +2 -1; Edit -3; 😀→ab +1 -1; ab→abc +1 -1.
	want := `{"additions":7,"deletions":6,"filesChanged":3}`
	if got := js(routetest.Want(t, reg, "GET", "/api/threads/t/diff-stats", "", 200)); got != want {
		t.Fatalf("diff-stats = %s", got)
	}
	var tua string
	var a, d, f int
	if err := db.QueryRow(`SELECT thread_updated_at, additions, deletions, files_changed FROM thread_diff_stats_cache WHERE id = 't'`).Scan(&tua, &a, &d, &f); err != nil || tua != ts+"#net" || a != 7 || d != 6 || f != 3 {
		t.Fatalf("cache = %v %s %d %d %d", err, tua, a, d, f)
	}
	// A cache hit returns the stored row even when the messages changed.
	exec(t, db, `UPDATE thread_diff_stats_cache SET additions = 42`)
	if got := js(routetest.Want(t, reg, "GET", "/api/threads/t/diff-stats", "", 200)); got != `{"additions":42,"deletions":6,"filesChanged":3}` {
		t.Fatalf("hit = %s", got)
	}
	// A new updatedAt recomputes and updates the row in place.
	exec(t, db, `UPDATE chat_threads SET updated_at = '2026-02-01T00:00:00.000Z'`)
	if got := js(routetest.Want(t, reg, "GET", "/api/threads/t/diff-stats", "", 200)); got != want {
		t.Fatalf("miss = %s", got)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM thread_diff_stats_cache WHERE additions = 7 AND thread_updated_at = '2026-02-01T00:00:00.000Z#net'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("updated cache rows = %d %v", n, err)
	}
}

// A file rewritten and edited counts once, by its final content, and an
// Edit counts the lines it changed (Discord: tangcuyu, the count kept
// growing). A row cached by the old count is recomputed.
func TestDiffStatsNet(t *testing.T) {
	db, reg := setupB8(t)
	thread(t, db, "t", "t", `{}`)
	toolMsg(t, db, "m1", "t", ts, `{"parts":[
		{"type":"tool-Write","state":"done","input":{"file_path":"/f","content":"1\n2\n3"}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"/g","old_string":"a\nb\nc","new_string":"a\nB\nc"}}]}`)
	toolMsg(t, db, "m2", "t", "2026-01-01T00:00:01.000Z", `{"parts":[
		{"type":"tool-Write","state":"done","input":{"file_path":"/f","content":"1\n2\n3\n4"}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"/f","old_string":"4","new_string":"4\n5"}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"/f","old_string":"\n","new_string":"\n\n","replace_all":true}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"/g","old_string":"x\ny","new_string":"y\nx"}}]}`)
	exec(t, db, `INSERT INTO thread_diff_stats_cache (id, thread_updated_at, additions, deletions, files_changed, created_at, updated_at) VALUES ('t', '`+ts+`', 99, 99, 9, '', '')`)
	// /f ends "1\n\n2\n\n3\n\n4\n\n5": 9 lines; /g +1 -1, then +1 -1.
	if got := js(routetest.Want(t, reg, "GET", "/api/threads/t/diff-stats", "", 200)); got != `{"additions":11,"deletions":2,"filesChanged":2}` {
		t.Fatalf("diff-stats = %s", got)
	}
	for _, c := range []struct {
		a, b           string
		added, removed int
	}{
		{"", "", 0, 0}, {"", "a", 1, 0}, {"a", "", 0, 1}, {"a\nb", "a\nb", 0, 0},
		{"a\nb\nc", "a\nc", 0, 1}, {"a\nb", "b\na", 1, 1}, {"x\ny\nz", "y\nz\nw", 1, 1},
	} {
		if a, r := lineDiffCounts(c.a, c.b); a != c.added || r != c.removed {
			t.Errorf("lineDiffCounts(%q, %q) = +%d -%d", c.a, c.b, a, r)
		}
	}
}

func TestToFixedAndRound(t *testing.T) {
	cases := []struct {
		x    float64
		want string
	}{
		{0, "0.0"}, {math.Copysign(0, -1), "0.0"}, {0.25, "0.3"}, {0.35, "0.3"}, {1.45, "1.4"}, {1.55, "1.6"},
		{9.95, "9.9"}, {9.96, "10.0"}, {-0.01, "-0.0"}, {-1.25, "-1.3"}, {123.456, "123.5"},
		{1e21, "1e+21"}, {math.NaN(), "NaN"}, {math.Inf(1), "Infinity"},
	}
	for _, c := range cases {
		if got := jsToFixed(c.x, 1); got != c.want {
			t.Errorf("(%v).toFixed(1) = %s, want %s", c.x, got, c.want)
		}
	}
	for x, want := range map[float64]float64{2.5: 3, -2.5: -2, 0.49999999999999994: 0, -0.6: -1, 33.33: 33} {
		if got := jsRound(x); got != want {
			t.Errorf("Math.round(%v) = %v, want %v", x, got, want)
		}
	}
}

func TestTraces(t *testing.T) {
	db, reg := setupB8(t)
	for i, st := range []string{"2026-01-01T00:00:01.000Z", "2026-01-01T00:00:03.000Z", "2026-01-01T00:00:02.000Z"} {
		id := string(rune('a' + i))
		exec(t, db, `INSERT INTO agent_op_traces (id, message_id, thread_id, started_at, created_at, updated_at, metadata) VALUES (?, ?, 't', ?, ?, ?, '{"k":1}')`,
			"op_"+id, id, st, st, st)
	}
	ids := func(target string) string {
		var out []string
		for _, x := range routetest.Obj(t, reg, "GET", target, "", 200).Val("traces").([]any) {
			out = append(out, x.(*jsonx.Object).Val("id").(string))
		}
		return strings.Join(out, ",")
	}
	for target, want := range map[string]string{
		"/api/threads/t/traces":           "op_b,op_c,op_a",
		"/api/threads/t/traces?limit=2":   "op_b,op_c",
		"/api/threads/t/traces?limit=0":   "op_b,op_c,op_a",
		"/api/threads/t/traces?limit=x":   "op_b,op_c,op_a",
		"/api/threads/t/traces?limit=-1":  "op_b,op_c,op_a",
		"/api/threads/t/traces?limit=1e9": "op_b,op_c,op_a",
		"/api/threads/u/traces":           "",
	} {
		if got := ids(target); got != want {
			t.Errorf("%s = %s, want %s", target, got, want)
		}
	}
	isDefer(t, reg, "GET", "/api/threads/t/traces?limit=1.5", "")
	isDefer(t, reg, "GET", "/api/threads/t/traces?limit=1&limit=2", "")
	tr := routetest.Obj(t, reg, "GET", "/api/threads/t/traces?limit=1", "", 200).Val("traces").([]any)[0].(*jsonx.Object)
	const opKeys = "id,messageId,threadId,surface,model,providerId,status,turnEndReason,turnEndReasonNormalized,turnEndReasonSource,stepCount,inputTokens,outputTokens,cachedInputTokens,cacheWriteInputTokens,reasoningTokens,totalTokens,contextTokens,durationMs,errorName,errorMessage,providerResponseId,metadata,startedAt,endedAt,createdAt,updatedAt"
	if strings.Join(tr.Keys(), ",") != opKeys || js(tr.Val("metadata")) != `{"k":1}` {
		t.Fatalf("trace = %s", js(tr))
	}
}

func TestMessageTrace(t *testing.T) {
	db, reg := setupB8(t)
	if e := routetest.Obj(t, reg, "GET", "/api/messages/m/trace", "", 404); e.Val("error") != "No trace for message" {
		t.Fatal(js(e))
	}
	rec, err := routetest.Do(t, reg, "GET", "/api/messages/m/trace?format=tree", "")
	if err != nil || rec.Code != 200 || rec.Body.String() != "(no trace for m)" || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("tree none = %v %d %q %q", err, rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}
	exec(t, db, `INSERT INTO agent_op_traces (id, message_id, thread_id, model, status, turn_end_reason, turn_end_reason_source, step_count,
		total_tokens, context_tokens, duration_ms, error_message, started_at, created_at, updated_at)
		VALUES ('op_x', 'm', 't', NULL, 'error', 'stop', 'provider', 2, 1250, 999, 1250, ?, ?, ?, ?)`, strings.Repeat("e", 130), ts, ts, ts)
	exec(t, db, `INSERT INTO agent_op_trace_steps (id, op_id, message_id, thread_id, seq, step_number, step_type, raw_finish_reason, input_tokens,
		output_tokens, cached_input_tokens, tool_call_count, tool_names, text_preview, duration_ms, created_at) VALUES
		('s2', 'op_x', 'm', 't', 2, 1, 'final', 'end_turn', 0, 5, 0, 0, NULL, ?, 50, ?),
		('s1', 'op_x', 'm', 't', 1, 0, 'tool', NULL, 3000, 1000, 1000, 2, '["Read",null]', NULL, 1050, ?)`,
		"a \n\t b"+strings.Repeat("y", 100), ts, ts)
	o := routetest.Obj(t, reg, "GET", "/api/messages/op_x/trace", "", 200)
	if strings.Join(o.Keys(), ",") != "op,steps" || len(o.Val("steps").([]any)) != 2 || o.Val("steps").([]any)[0].(*jsonx.Object).Val("id") != "s1" {
		t.Fatalf("trace = %s", js(o))
	}
	if js(routetest.Obj(t, reg, "GET", "/api/messages/m/trace", "", 200)) != js(o) {
		t.Fatal("by message id differs")
	}
	rec, _ = routetest.Do(t, reg, "GET", "/api/messages/m/trace?format=tree", "")
	want := strings.Join([]string{
		"Agent Operation op_x ? 2 steps 1.3s [error]",
		"├─ Step 1 [tool] 1.1s",
		"│  ├─ LLM in:3.0k out:1.0k tokens cache:33%",
		"│  ├─ → 2 tool_calls: [Read, ]",
		"└─ Step 2 [final] 0.1s",
		"   ├─ LLM in:0 out:5 tokens",
		"   └─ Output a b" + strings.Repeat("y", 77) + " (end_turn)",
		`   done turnEndReason=stop (provider) tokens=1.3k ctx=999 error="` + strings.Repeat("e", 120) + `"`,
	}, "\n")
	if rec.Body.String() != want {
		t.Fatalf("tree =\n%s\nwant\n%s", rec.Body.String(), want)
	}
	exec(t, db, `UPDATE agent_op_trace_steps SET tool_names = '"Read"' WHERE id = 's1'`)
	isDefer(t, reg, "GET", "/api/messages/m/trace?format=tree", "")
	exec(t, db, `UPDATE agent_op_trace_steps SET tool_names = '{bad' WHERE id = 's1'`)
	isDefer(t, reg, "GET", "/api/messages/m/trace", "")
}
