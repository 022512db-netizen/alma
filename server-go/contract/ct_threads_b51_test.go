//go:build contract

package contract

import (
	"testing"
	"time"
)

// TestCtThreadsB51 reads a thread's agent crew (B51): missions newest update
// first, runs and handoffs by createdAt, the summary counts, a harness
// mission's sprints, contracts and evaluations, and run summaries kept from
// the stored columns when Node has no task record. Node, Go, go-proxy and
// TURNS share one golden.
func TestCtThreadsB51(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	n := newB22Norm()
	var lines []string
	tid := str(ctThread(t, c, nil)["id"])
	n.add(tid, "<t>")
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM sprint_evaluations WHERE id LIKE 'ct-b51-%'`)
		ctExec(t, db, `DELETE FROM sprint_contracts WHERE id LIKE 'ct-b51-%'`)
		ctExec(t, db, `DELETE FROM mission_sprints WHERE id LIKE 'ct-b51-%'`)
		ctExec(t, db, `DELETE FROM agent_handoffs WHERE id LIKE 'ct-b51-%'`)
		ctExec(t, db, `DELETE FROM agent_runs WHERE id LIKE 'ct-b51-%'`)
		ctExec(t, db, `DELETE FROM agent_missions WHERE id LIKE 'ct-b51-%'`)
	})
	step := func(name string, r *ctResp) {
		lines = append(lines, name+" "+itoa(r.Status)+" "+n.str(string(r.Body)))
	}
	base := "/api/threads/" + esc(tid) + "/agent-crew"

	// route: GET /api/threads/:threadId/agent-crew
	step("empty", c.get(base))
	step("missing thread", c.get("/api/threads/ct-b51-no-such-thread/agent-crew"))

	ctExec(t, db, `INSERT INTO agent_missions (id, thread_id, root_message_id, title, objective, status, created_at, updated_at) VALUES
		('ct-b51-m1', ?, 'r1', 'Plain', 'stored objective', 'running', '2026-01-01T00:00:00.000Z', '2026-01-03T00:00:00.000Z'),
		('ct-b51-m2', ?, 'r2', 'Empty', 'kept', 'completed', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`, tid, tid)
	ctExec(t, db, `INSERT INTO agent_missions (id, thread_id, root_message_id, title, objective, status, created_at, updated_at, harness_mode, max_iterations, current_phase) VALUES
		('ct-b51-m3', ?, 'r3', 'Harness', 'h', 'running', '2026-01-01T00:00:00.000Z', '2026-01-02T00:00:00.000Z', 'sprint', 3, 'evaluate')`, tid)
	ctExec(t, db, `INSERT INTO agent_runs (id, mission_id, task_id, agent_id, agent_name, parent_run_id, spawned_by_handoff_id, execution_mode, model, status, input_summary, output_summary, created_at, updated_at, harness_role, sprint_id, attempt_number) VALUES
		('ct-b51-r2', 'ct-b51-m1', 'ct-b51-task-2', 'a', 'A', 'ct-b51-r1', 'ct-b51-h1', 'background', 'p:m', 'failed', 'second in', 'second out', '2026-01-01T00:00:02.000Z', 'u', NULL, NULL, NULL),
		('ct-b51-r1', 'ct-b51-m1', 'ct-b51-task-1', 'a', 'A', NULL, NULL, 'inline', NULL, 'completed', 'first in', NULL, '2026-01-01T00:00:01.000Z', 'u', NULL, NULL, NULL),
		('ct-b51-r3', 'ct-b51-m1', 'ct-b51-task-3', 'b', 'B', NULL, NULL, 'inline', NULL, 'cancelled', 'third', NULL, '2026-01-01T00:00:03.000Z', 'u', NULL, NULL, NULL),
		('ct-b51-r4', 'ct-b51-m3', 'ct-b51-task-4', 'g', 'G', NULL, NULL, 'inline', NULL, 'running', 'gen', NULL, '2026-01-01T00:00:01.000Z', 'u', 'generator', 'ct-b51-s1', 2)`)
	ctExec(t, db, `INSERT INTO agent_handoffs (id, mission_id, from_run_id, to_agent_id, to_agent_name, to_run_id, status, packet, result_summary, created_at, updated_at) VALUES
		('ct-b51-h1', 'ct-b51-m1', 'ct-b51-r1', 'b', 'B', 'ct-b51-r2', 'completed', '{"goal":"g","notes":[1,2.50]}', 'stored result', '2026-01-01T00:00:01.500Z', 'u')`)
	ctExec(t, db, `INSERT INTO mission_sprints (id, mission_id, sprint_number, title, description, agent_id, status, created_at, updated_at) VALUES
		('ct-b51-s2', 'ct-b51-m3', 2, 'Two', 'd2', NULL, 'pending', 'c', 'u'),
		('ct-b51-s1', 'ct-b51-m3', 1, 'One', 'd1', 'g', 'in_progress', 'c', 'u')`)
	ctExec(t, db, `INSERT INTO sprint_contracts (id, sprint_id, version, criteria, negotiation_log, status, created_at, updated_at) VALUES
		('ct-b51-c1', 'ct-b51-s1', 2, '[{"id":"x","text":"works"}]', '[{"from":"e"}]', 'agreed', 'c1', 'u')`)
	ctExec(t, db, `INSERT INTO sprint_evaluations (id, sprint_id, contract_id, attempt_number, generator_run_id, evaluator_run_id, grades, overall_passed, feedback_summary, created_at, updated_at) VALUES
		('ct-b51-e2', 'ct-b51-s1', 'ct-b51-c1', 2, 'ct-b51-r4', NULL, '{"x":true}', 1, NULL, 'c', 'u'),
		('ct-b51-e1', 'ct-b51-s1', 'ct-b51-c1', 1, NULL, NULL, '{"x":false}', 0, 'fix it', 'c', 'u')`)
	step("crew", c.get(base))

	if ctServer() == "go" && b24HasLog(t) {
		needle := "[threads-b51] agent crew of " + tid + " in Go (3 missions)"
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
	}
	goldenCompare(t, "threads_b51.golden", lines)
}
