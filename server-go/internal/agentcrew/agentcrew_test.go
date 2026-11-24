package agentcrew

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE chat_threads (id TEXT PRIMARY KEY);
CREATE TABLE agent_missions (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, root_message_id TEXT NOT NULL, title TEXT NOT NULL,
 objective TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'running', shared_summary TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE UNIQUE INDEX idx_agent_missions_thread_root ON agent_missions(thread_id, root_message_id);
CREATE TABLE agent_runs (id TEXT PRIMARY KEY, mission_id TEXT NOT NULL, task_id TEXT NOT NULL UNIQUE, agent_id TEXT NOT NULL,
 agent_name TEXT NOT NULL, parent_run_id TEXT, spawned_by_handoff_id TEXT, execution_mode TEXT NOT NULL, model TEXT,
 status TEXT NOT NULL DEFAULT 'queued', input_summary TEXT NOT NULL, output_summary TEXT, created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL, harness_role TEXT, sprint_id TEXT, attempt_number INTEGER);
CREATE TABLE agent_handoffs (id TEXT PRIMARY KEY, mission_id TEXT NOT NULL, from_run_id TEXT, to_agent_id TEXT NOT NULL,
 to_agent_name TEXT NOT NULL, to_run_id TEXT, status TEXT NOT NULL DEFAULT 'created', packet TEXT NOT NULL, result_summary TEXT,
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
INSERT INTO chat_threads (id) VALUES ('th1');
`

func TestSummarizeText(t *testing.T) {
	for _, c := range []struct {
		in   string
		max  int
		want string
	}{
		{"  a \n\t b  ", 72, "a b"},
		{"one two three four five", 12, "one two…"},
		{"abcdefghijklmnop", 10, "abcdefghi…"},
	} {
		if got, ok := SummarizeText(c.in, c.max); !ok || got != c.want {
			t.Errorf("SummarizeText(%q, %d) = %q %v, want %q", c.in, c.max, got, ok, c.want)
		}
	}
	if _, ok := SummarizeText("abc😀def", 5); ok {
		t.Error("a cut through a surrogate pair must defer")
	}
}

func TestNormalizePacket(t *testing.T) {
	got, ok := NormalizePacket(nil, "  Do it ", "the   prompt\ntext")
	if !ok {
		t.Fatal("not ok")
	}
	want := `{"goal":"Do it","context":["the prompt text"],"constraints":[],"deliverable":"Return a concise summary of the work completed and the important outcomes.","acceptanceCriteria":[],"artifactRefs":[],"writeBack":"summary"}`
	if s := jsjson.MarshalString(got); s != want {
		t.Errorf("packet = %s\nwant %s", s, want)
	}
	in := jsjson.Obj("goal", " G ", "context", []any{" c ", "", 3.0}, "constraints", []any{"k"}, "deliverable", "D", "writeBack", "patch", "artifactRefs", []any{"a"})
	got, _ = NormalizePacket(in, "", "p")
	want = `{"goal":"G","context":["c"],"constraints":["k"],"deliverable":"D","acceptanceCriteria":[],"artifactRefs":["a"],"writeBack":"patch"}`
	if s := jsjson.MarshalString(got); s != want {
		t.Errorf("packet = %s\nwant %s", s, want)
	}
	got, _ = NormalizePacket(jsjson.Obj("writeBack", "nope"), " ", "p")
	if g, _ := got.Get("goal"); g != "Complete the delegated task." {
		t.Errorf("goal = %v", g)
	}
	if w, _ := got.Get("writeBack"); w != "summary" {
		t.Errorf("writeBack = %v", w)
	}
}

func params(t *testing.T, taskID, parent string) TaskParams {
	t.Helper()
	s, ok := Prepare("Find files", "Look for the config files", nil)
	if !ok {
		t.Fatal("prepare")
	}
	return TaskParams{TaskID: taskID, ThreadID: "th1", RootMessageID: "m1", AgentID: "explore", AgentName: "explore",
		ExecutionMode: "explore", Model: "p:m", ParentTaskID: parent, Summaries: s}
}

func one(t *testing.T, db *sql.DB, q string, args ...any) string {
	t.Helper()
	var s sql.NullString
	if err := db.QueryRow(q, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return s.String
}

// A run that finishes after the database closed (a restart reaped its
// server) records nothing instead of panicking on a nil handle.
func TestUpdateRunByTaskNilDB(t *testing.T) {
	sum := "done"
	if err := UpdateRunByTask(context.Background(), nil, "x", "completed", &sum); err != nil {
		t.Fatal(err)
	}
}

func TestRegisterTask(t *testing.T) {
	ctx := context.Background()
	db := routetest.DB(t, schema)

	// No thread context: nothing written.
	if c, err := RegisterTask(ctx, db, TaskParams{TaskID: "x"}); err != nil || c != (Context{}) {
		t.Fatalf("empty = %+v %v", c, err)
	}

	c, err := RegisterTask(ctx, db, params(t, "t1", ""))
	if err != nil || c.MissionID == "" || c.RunID == "" || c.HandoffID == "" || c.ParentRunID != "" {
		t.Fatalf("register = %+v %v", c, err)
	}
	if got := one(t, db, `SELECT title || '|' || objective || '|' || status FROM agent_missions WHERE id = ?`, c.MissionID); got != "Find files|Look for the config files|running" {
		t.Errorf("mission = %q", got)
	}
	if got := one(t, db, `SELECT task_id || '|' || agent_id || '|' || model || '|' || status || '|' || input_summary || '|' || spawned_by_handoff_id FROM agent_runs WHERE id = ?`, c.RunID); got != "t1|explore|p:m|queued|Look for the config files|"+c.HandoffID {
		t.Errorf("run = %q", got)
	}
	if got := one(t, db, `SELECT to_run_id || '|' || status || '|' || packet FROM agent_handoffs WHERE id = ?`, c.HandoffID); !strings.HasPrefix(got, c.RunID+`|accepted|{"goal":"Find files","context":["Look for the config files"]`) {
		t.Errorf("handoff = %q", got)
	}

	// A subagent's own Task: the same mission, parent run linked.
	c2, err := RegisterTask(ctx, db, params(t, "t2", "t1"))
	if err != nil || c2.MissionID != c.MissionID || c2.ParentRunID != c.RunID {
		t.Fatalf("child = %+v %v", c2, err)
	}
	if got := one(t, db, `SELECT from_run_id FROM agent_handoffs WHERE id = ?`, c2.HandoffID); got != c.RunID {
		t.Errorf("from_run_id = %q", got)
	}

	// Resume: the run is reused and reset to queued.
	db.Exec(`UPDATE agent_runs SET status = 'completed', output_summary = 'done' WHERE id = ?`, c.RunID)
	db.Exec(`UPDATE agent_handoffs SET result_summary = 'done', status = 'completed' WHERE id = ?`, c.HandoffID)
	c3, err := RegisterTask(ctx, db, params(t, "t1", ""))
	if err != nil || c3.RunID != c.RunID || c3.HandoffID != c.HandoffID {
		t.Fatalf("resume = %+v %v", c3, err)
	}
	if got := one(t, db, `SELECT status || '|' || coalesce(output_summary, 'NULL') FROM agent_runs WHERE id = ?`, c.RunID); got != "queued|NULL" {
		t.Errorf("resumed run = %q", got)
	}
	if got := one(t, db, `SELECT status || '|' || coalesce(result_summary, 'NULL') FROM agent_handoffs WHERE id = ?`, c.HandoffID); got != "accepted|NULL" {
		t.Errorf("resumed handoff = %q", got)
	}
	if n := one(t, db, `SELECT count(*) FROM agent_runs`); n != "2" {
		t.Errorf("runs = %s", n)
	}

	// Mission status follows its runs.
	db.Exec(`UPDATE agent_runs SET status = 'completed'`)
	if err := refreshMissionStatus(ctx, db, c.MissionID); err != nil {
		t.Fatal(err)
	}
	if got := one(t, db, `SELECT status FROM agent_missions WHERE id = ?`, c.MissionID); got != "completed" {
		t.Errorf("mission status = %q", got)
	}

	// A thread that is not there: Node's foreign key fails.
	p := params(t, "t9", "")
	p.ThreadID = "gone"
	if _, err := RegisterTask(ctx, db, p); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Errorf("missing thread = %v", err)
	}
}
