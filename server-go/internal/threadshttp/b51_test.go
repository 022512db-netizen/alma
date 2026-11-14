package threadshttp

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const b51Schema = b8Schema + `
CREATE TABLE agent_runs (id TEXT PRIMARY KEY, mission_id TEXT NOT NULL, task_id TEXT NOT NULL UNIQUE, agent_id TEXT NOT NULL,
 agent_name TEXT NOT NULL, parent_run_id TEXT, spawned_by_handoff_id TEXT, execution_mode TEXT NOT NULL, model TEXT,
 status TEXT NOT NULL DEFAULT 'queued', input_summary TEXT NOT NULL, output_summary TEXT, created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL, harness_role TEXT, sprint_id TEXT, attempt_number INTEGER);
CREATE TABLE agent_handoffs (id TEXT PRIMARY KEY, mission_id TEXT NOT NULL, from_run_id TEXT, to_agent_id TEXT NOT NULL,
 to_agent_name TEXT NOT NULL, to_run_id TEXT, status TEXT NOT NULL DEFAULT 'created', packet TEXT NOT NULL, result_summary TEXT,
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
`

func setupB51(t *testing.T, tasks *string) (*sql.DB, *router.Registry, *int) {
	t.Helper()
	db := routetest.DB(t, schema)
	exec(t, db, b51Schema)
	calls := 0
	reg := router.New("")
	Register(reg, &Service{DB: func() *sql.DB { return db }, Tasks: func(context.Context) (string, error) {
		calls++
		if tasks == nil {
			return "", errors.New("no bridge")
		}
		return *tasks, nil
	}})
	return db, reg, &calls
}

func TestB51SummarizeCrewMarkdown(t *testing.T) {
	for _, c := range []struct {
		in   string
		max  int
		want string
	}{
		{"  a  \r\nb\t \rc\n\n\n\nd  ", 220, "a\nb\nc\n\nd"},
		{"short", 5, "short"},
		{"one two three four five", 12, "one two…"}, // cut at the last space (>= 7)
		{"abcdefghijklmnop", 10, "abcdefghi…"},      // no break: max-1 units
		{"ab cdefghijklmnop", 10, "ab cdefgh…"},     // a break before 60% is ignored
		{"abcdefgh  xyz", 11, "abcdefgh…"},          // trimEnd before and after the cut
		{"日本語のテキストです", 5, "日本語の…"},
	} {
		got, ok := summarizeCrewMarkdown(c.in, c.max)
		if !ok || got != c.want {
			t.Errorf("summarize(%q, %d) = %q %v, want %q", c.in, c.max, got, ok, c.want)
		}
	}
	if _, ok := summarizeCrewMarkdown("abc😀def", 5); ok {
		t.Error("a cut through a surrogate pair must defer")
	}
	if got, ok := summarizeCrewMarkdown("ab😀cdef", 5); !ok || got != "ab😀…" {
		t.Errorf("pair kept whole: %q %v", got, ok)
	}
}

func TestB51AgentCrew(t *testing.T) {
	tasks := `[{"id":"task-1","prompt":"  Build the thing\n\n\n\nwith care  ","result":{"result":"  done well  "}},` +
		`{"id":"task-2","prompt":null,"result":{"result":"","error":"it broke"}},` +
		`{"id":"task-3","prompt":"second prompt","result":"plain"},{"id":"other","prompt":"x"}]`
	db, reg, calls := setupB51(t, &tasks)

	// No missions: no bridge call.
	if got := js(routetest.Want(t, reg, "GET", "/api/threads/none/agent-crew", "", 200)); got != `{"missions":[]}` {
		t.Fatalf("empty = %s", got)
	}
	if *calls != 0 {
		t.Fatalf("calls %d", *calls)
	}

	exec(t, db, `INSERT INTO agent_missions (id, thread_id, root_message_id, title, objective, created_at, updated_at) VALUES
		('m1', 't', 'r', 'Plain', 'stored objective', '2026-01-01T00:00:00.000Z', '2026-01-03T00:00:00.000Z'),
		('m2', 't', 'r', 'Empty', 'kept', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`)
	exec(t, db, `INSERT INTO agent_missions (id, thread_id, root_message_id, title, objective, created_at, updated_at, harness_mode, max_iterations) VALUES
		('m3', 't', 'r', 'Harness', 'h', '2026-01-01T00:00:00.000Z', '2026-01-02T00:00:00.000Z', 'sprint', 2),
		('m4', 't', 'r', 'Harness none', 'h', '2026-01-01T00:00:00.000Z', '2026-01-00T00:00:00.000Z', 'sprint', NULL)`)
	exec(t, db, `INSERT INTO agent_runs (id, mission_id, task_id, agent_id, agent_name, spawned_by_handoff_id, execution_mode, status, input_summary, created_at, updated_at) VALUES
		('r2', 'm1', 'task-2', 'a', 'A', 'h1', 'inline', 'failed', 'in2', '2026-01-01T00:00:02.000Z', 'u'),
		('r1', 'm1', 'task-1', 'a', 'A', NULL, 'inline', 'completed', 'in1', '2026-01-01T00:00:01.000Z', 'u'),
		('r3', 'm1', 'task-gone', 'a', 'A', 'h2', 'inline', 'running', 'in3', '2026-01-01T00:00:03.000Z', 'u'),
		('r4', 'm3', 'task-3', 'a', 'A', NULL, 'inline', 'queued', 'in4', '2026-01-01T00:00:01.000Z', 'u')`)
	exec(t, db, `INSERT INTO agent_handoffs (id, mission_id, to_agent_id, to_agent_name, packet, created_at, updated_at) VALUES
		('h1', 'm1', 'b', 'B', '{"goal":"g"}', '2026-01-01T00:00:01.000Z', 'u'),
		('h2', 'm1', 'b', 'B', '{"goal":"g2"}', '2026-01-01T00:00:02.000Z', 'u')`)
	exec(t, db, `INSERT INTO mission_sprints (id, mission_id, sprint_number, title, description, created_at, updated_at) VALUES
		('s1', 'm3', 1, 'S', 'd', 'c', 'u')`)
	exec(t, db, `INSERT INTO sprint_contracts (id, sprint_id, criteria, created_at, updated_at) VALUES ('c1', 's1', '[{"id":"x"}]', 'c', 'u')`)

	got := js(routetest.Want(t, reg, "GET", "/api/threads/t/agent-crew", "", 200))
	want := `{"missions":[` +
		`{"id":"m1","threadId":"t","rootMessageId":"r","title":"Plain","objective":"Build the thing\n\nwith care","status":"running","sharedSummary":null,"harnessMode":null,"specArtifactPath":null,"maxIterations":null,"currentPhase":null,"currentSprintId":null,"createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-03T00:00:00.000Z",` +
		`"runs":[` +
		`{"id":"r1","missionId":"m1","taskId":"task-1","agentId":"a","agentName":"A","parentRunId":null,"spawnedByHandoffId":null,"executionMode":"inline","model":null,"status":"completed","inputSummary":"Build the thing\n\nwith care","outputSummary":"done well","harnessRole":null,"sprintId":null,"attemptNumber":null,"createdAt":"2026-01-01T00:00:01.000Z","updatedAt":"u"},` +
		`{"id":"r2","missionId":"m1","taskId":"task-2","agentId":"a","agentName":"A","parentRunId":null,"spawnedByHandoffId":"h1","executionMode":"inline","model":null,"status":"failed","inputSummary":"in2","outputSummary":"it broke","harnessRole":null,"sprintId":null,"attemptNumber":null,"createdAt":"2026-01-01T00:00:02.000Z","updatedAt":"u"},` +
		`{"id":"r3","missionId":"m1","taskId":"task-gone","agentId":"a","agentName":"A","parentRunId":null,"spawnedByHandoffId":"h2","executionMode":"inline","model":null,"status":"running","inputSummary":"in3","outputSummary":null,"harnessRole":null,"sprintId":null,"attemptNumber":null,"createdAt":"2026-01-01T00:00:03.000Z","updatedAt":"u"}],` +
		`"handoffs":[` +
		`{"id":"h1","missionId":"m1","fromRunId":null,"toAgentId":"b","toAgentName":"B","toRunId":null,"status":"created","packet":{"goal":"g"},"resultSummary":"it broke","createdAt":"2026-01-01T00:00:01.000Z","updatedAt":"u"},` +
		`{"id":"h2","missionId":"m1","fromRunId":null,"toAgentId":"b","toAgentName":"B","toRunId":null,"status":"created","packet":{"goal":"g2"},"resultSummary":null,"createdAt":"2026-01-01T00:00:02.000Z","updatedAt":"u"}],` +
		`"summary":{"totalRuns":3,"completedRuns":1,"failedRuns":1,"activeRuns":1}},` +
		`{"id":"m3","threadId":"t","rootMessageId":"r","title":"Harness","objective":"second prompt","status":"running","sharedSummary":null,"harnessMode":"sprint","specArtifactPath":null,"maxIterations":2,"currentPhase":null,"currentSprintId":null,"createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-02T00:00:00.000Z",` +
		`"runs":[{"id":"r4","missionId":"m3","taskId":"task-3","agentId":"a","agentName":"A","parentRunId":null,"spawnedByHandoffId":null,"executionMode":"inline","model":null,"status":"queued","inputSummary":"second prompt","outputSummary":null,"harnessRole":null,"sprintId":null,"attemptNumber":null,"createdAt":"2026-01-01T00:00:01.000Z","updatedAt":"u"}],` +
		`"handoffs":[],"summary":{"totalRuns":1,"completedRuns":0,"failedRuns":0,"activeRuns":1},` +
		`"sprints":[{"id":"s1","missionId":"m3","sprintNumber":1,"title":"S","description":"d","agentId":null,"status":"pending","createdAt":"c","updatedAt":"u"}],` +
		`"contracts":[{"id":"c1","sprintId":"s1","version":1,"criteria":[{"id":"x"}],"negotiationLog":null,"status":"draft","createdAt":"c","updatedAt":"u"}],"evaluations":[]},` +
		`{"id":"m2","threadId":"t","rootMessageId":"r","title":"Empty","objective":"kept","status":"running","sharedSummary":null,"harnessMode":null,"specArtifactPath":null,"maxIterations":null,"currentPhase":null,"currentSprintId":null,"createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-01T00:00:00.000Z",` +
		`"runs":[],"handoffs":[],"summary":{"totalRuns":0,"completedRuns":0,"failedRuns":0,"activeRuns":0}},` +
		`{"id":"m4","threadId":"t","rootMessageId":"r","title":"Harness none","objective":"h","status":"running","sharedSummary":null,"harnessMode":"sprint","specArtifactPath":null,"maxIterations":null,"currentPhase":null,"currentSprintId":null,"createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-00T00:00:00.000Z",` +
		`"runs":[],"handoffs":[],"summary":{"totalRuns":0,"completedRuns":0,"failedRuns":0,"activeRuns":0},"sprints":[],"contracts":[],"evaluations":[]}]}`
	if got != want {
		t.Fatalf("crew\n got %s\nwant %s", got, want)
	}
	if *calls != 1 {
		t.Fatalf("one bridge call per request, got %d", *calls)
	}

	// Records Node would throw on, a lone surrogate, a bridge failure.
	for _, bad := range []string{
		`[{"id":"task-1","prompt":5}]`,
		`[{"id":"task-1","result":{"result":{"x":1}}}]`,
		`[{"id":"task-1","prompt":"\ud800"}]`,
		`{"id":"task-1"}`,
		`[{"prompt":"no id"}]`,
	} {
		tasks = bad
		if _, err := routetest.Do(t, reg, "GET", "/api/threads/t/agent-crew", ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	_, reg2, _ := setupB51(t, nil)
	if _, err := routetest.Do(t, reg2, "GET", "/api/threads/t/agent-crew", ""); err != nil {
		t.Fatalf("an empty db answers without the bridge: %v", err)
	}
}
