package agentcrew

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/dbrow"
)

// TaskParams are registerTaskCrewContext's params, with the summaries
// already made (Prepare) so nothing is written when one cannot be.
type TaskParams struct {
	TaskID        string
	ThreadID      string
	RootMessageID string
	AgentID       string
	AgentName     string
	ExecutionMode string
	Model         string
	// ParentTaskID is getParentAgentTaskIdFromContext(): the task whose
	// subagent session makes this call ("" for a main turn).
	ParentTaskID string
	Summaries
}

// Summaries are the texts registerTaskCrewContext derives from the call.
type Summaries struct {
	Title        string // summarizeAgentCrewText(description, 72)
	Objective    string // summarizeAgentCrewMarkdown(prompt, 480)
	InputSummary string // summarizeAgentCrewMarkdown(prompt, 240)
	Packet       *jsjson.Object
}

// Prepare makes the call's summaries; ok is false when Go cannot reproduce
// one (a cut through a surrogate pair).
func Prepare(description, prompt string, handoff *jsjson.Object) (Summaries, bool) {
	var s Summaries
	var ok1, ok2, ok3, ok4 bool
	s.Title, ok1 = SummarizeText(description, 72)
	s.Objective, ok2 = SummarizeMarkdown(prompt, 480)
	s.InputSummary, ok3 = SummarizeMarkdown(prompt, 240)
	s.Packet, ok4 = NormalizePacket(handoff, description, prompt)
	return s, ok1 && ok2 && ok3 && ok4
}

// Context is registerTaskCrewContext's answer; empty fields are undefined.
type Context struct {
	MissionID   string
	RunID       string
	HandoffID   string
	ParentRunID string
}

// RegisterTask is registerTaskCrewContext. Like Node, a failure part way
// leaves what was written and answers an empty Context.
func RegisterTask(ctx context.Context, db *sql.DB, p TaskParams) (Context, error) {
	if p.ThreadID == "" || p.RootMessageID == "" || db == nil {
		return Context{}, nil
	}
	return registerTask(ctx, db, p)
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func registerTask(ctx context.Context, db *sql.DB, p TaskParams) (Context, error) {
	title := p.Title
	if title == "" {
		title = p.AgentName
	}
	missionID, err := getOrCreateMission(ctx, db, p.ThreadID, p.RootMessageID, title, p.Objective)
	if err != nil {
		return Context{}, err
	}
	var parentRunID string
	if p.ParentTaskID != "" {
		parentRunID, _, err = runByTask(ctx, db, p.ParentTaskID)
		if err != nil {
			return Context{}, err
		}
	}
	packet, err := jsjson.Marshal(p.Packet)
	if err != nil {
		return Context{}, err
	}
	existingID, existingHandoff, err := runByTask(ctx, db, p.TaskID)
	if err != nil {
		return Context{}, err
	}
	if existingID != "" {
		if existingHandoff != "" {
			set := "packet = ?, status = 'accepted', result_summary = NULL"
			args := []any{string(packet)}
			if parentRunID != "" {
				set += ", from_run_id = ?"
				args = append(args, parentRunID)
			}
			if err := updateHandoff(ctx, db, existingHandoff, set, args...); err != nil {
				return Context{}, err
			}
		}
		// updateAgentRun: the run, then (status and outputSummary given)
		// the handoff it was spawned by, then the mission's status.
		res, err := db.ExecContext(ctx, `UPDATE agent_runs SET agent_id = ?, agent_name = ?, parent_run_id = ?, execution_mode = ?, model = ?, status = 'queued', input_summary = ?, output_summary = NULL, updated_at = ? WHERE id = ?`,
			p.AgentID, p.AgentName, nullable(parentRunID), p.ExecutionMode, nullable(p.Model), p.InputSummary, dbrow.Now(), existingID)
		if err != nil {
			return Context{}, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			if existingHandoff != "" {
				if err := updateHandoff(ctx, db, existingHandoff, "result_summary = NULL"); err != nil {
					return Context{}, err
				}
			}
			var mission string
			if err := db.QueryRowContext(ctx, `SELECT mission_id FROM agent_runs WHERE id = ?`, existingID).Scan(&mission); err != nil {
				return Context{}, err
			}
			if err := refreshMissionStatus(ctx, db, mission); err != nil {
				return Context{}, err
			}
		}
		return Context{MissionID: missionID, RunID: existingID, HandoffID: existingHandoff, ParentRunID: parentRunID}, nil
	}

	// createAgentHandoff, then createAgentRun.
	handoffID := dbrow.NewID()
	now := dbrow.Now()
	if _, err := db.ExecContext(ctx, `INSERT INTO agent_handoffs (id, mission_id, from_run_id, to_agent_id, to_agent_name, to_run_id, status, packet, result_summary, created_at, updated_at) VALUES (?, ?, ?, ?, ?, NULL, 'created', ?, NULL, ?, ?)`,
		handoffID, missionID, nullable(parentRunID), p.AgentID, p.AgentName, string(packet), now, now); err != nil {
		return Context{}, err
	}
	if err := touchMission(ctx, db, missionID); err != nil {
		return Context{}, err
	}
	runID := dbrow.NewID()
	now = dbrow.Now()
	if _, err := db.ExecContext(ctx, `INSERT INTO agent_runs (id, mission_id, task_id, agent_id, agent_name, parent_run_id, spawned_by_handoff_id, execution_mode, model, status, input_summary, output_summary, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', ?, NULL, ?, ?)`,
		runID, missionID, p.TaskID, p.AgentID, p.AgentName, nullable(parentRunID), handoffID, p.ExecutionMode, nullable(p.Model), p.InputSummary, now, now); err != nil {
		return Context{}, err
	}
	if err := updateHandoff(ctx, db, handoffID, "to_run_id = ?, status = 'accepted'", runID); err != nil {
		return Context{}, err
	}
	if err := refreshMissionStatus(ctx, db, missionID); err != nil {
		return Context{}, err
	}
	return Context{MissionID: missionID, RunID: runID, HandoffID: handoffID, ParentRunID: parentRunID}, nil
}

// getOrCreateMission is getOrCreateAgentMission. The thread must exist
// (Node's connection enforces the foreign key).
func getOrCreateMission(ctx context.Context, db *sql.DB, threadID, rootMessageID, title, objective string) (string, error) {
	find := func() (string, error) {
		var id string
		err := db.QueryRowContext(ctx, `SELECT id FROM agent_missions WHERE thread_id = ? AND root_message_id = ?`, threadID, rootMessageID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return id, err
	}
	if id, err := find(); err != nil || id != "" {
		return id, err
	}
	var one int
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM chat_threads WHERE id = ?`, threadID).Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("FOREIGN KEY constraint failed")
		}
		return "", err
	}
	id := dbrow.NewID()
	now := dbrow.Now()
	_, err := db.ExecContext(ctx, `INSERT INTO agent_missions (id, thread_id, root_message_id, title, objective, status, shared_summary, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'running', NULL, ?, ?)`,
		id, threadID, rootMessageID, title, objective, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			if raced, ferr := find(); ferr == nil && raced != "" {
				return raced, nil
			}
		}
		return "", err
	}
	return id, nil
}

// runByTask is getAgentRunByTaskId's id and spawnedByHandoffId.
func runByTask(ctx context.Context, db *sql.DB, taskID string) (id, handoffID string, err error) {
	var h sql.NullString
	err = db.QueryRowContext(ctx, `SELECT id, spawned_by_handoff_id FROM agent_runs WHERE task_id = ?`, taskID).Scan(&id, &h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return id, h.String, err
}

// updateHandoff is updateAgentHandoff: the row (when it exists) with
// updatedAt, then touchAgentMission.
func updateHandoff(ctx context.Context, db *sql.DB, id, set string, args ...any) error {
	var mission string
	err := db.QueryRowContext(ctx, `SELECT mission_id FROM agent_handoffs WHERE id = ?`, id).Scan(&mission)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	args = append(args, dbrow.Now(), id)
	if _, err := db.ExecContext(ctx, `UPDATE agent_handoffs SET `+set+`, updated_at = ? WHERE id = ?`, args...); err != nil {
		return err
	}
	return touchMission(ctx, db, mission)
}

func touchMission(ctx context.Context, db *sql.DB, id string) error {
	_, err := db.ExecContext(ctx, `UPDATE agent_missions SET updated_at = ? WHERE id = ?`, dbrow.Now(), id)
	return err
}

// refreshMissionStatus is refreshAgentMissionStatus.
func refreshMissionStatus(ctx context.Context, db *sql.DB, id string) error {
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM agent_missions WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT status FROM agent_runs WHERE mission_id = ?`, id)
	if err != nil {
		return err
	}
	var statuses []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		statuses = append(statuses, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(statuses) == 0 {
		return nil
	}
	has := func(set ...string) bool {
		for _, s := range statuses {
			for _, w := range set {
				if s == w {
					return true
				}
			}
		}
		return false
	}
	next := "running"
	switch {
	case has("running", "queued"):
	case has("failed", "cancelled"):
		next = "failed"
	default:
		all := true
		for _, s := range statuses {
			if s != "completed" {
				all = false
			}
		}
		if all {
			next = "completed"
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE agent_missions SET status = ?, updated_at = ? WHERE id = ?`, next, dbrow.Now(), id)
	return err
}

// RunStatus is syncTaskStatusToCrew's mapping of a task status.
func RunStatus(taskStatus string) string {
	switch taskStatus {
	case "running", "failed", "completed":
		return taskStatus
	}
	return "queued"
}

// UpdateRunByTask is updateAgentRunByTaskId with syncTaskStatusToCrew's
// (outputSummary nil) or syncTaskResultToCrew's updates: the run's status
// and summary with updatedAt, the handoff that spawned it, and the
// mission's status. A task without a run is a no-op.
func UpdateRunByTask(ctx context.Context, db *sql.DB, taskID, status string, outputSummary *string) error {
	if db == nil { // the database closed under a run still finishing
		return nil
	}
	var id, mission string
	var handoff sql.NullString
	err := db.QueryRowContext(ctx, `SELECT id, mission_id, spawned_by_handoff_id FROM agent_runs WHERE task_id = ?`, taskID).Scan(&id, &mission, &handoff)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	set, args := `status = ?`, []any{status}
	if outputSummary != nil {
		set += `, output_summary = ?`
		args = append(args, *outputSummary)
	}
	args = append(args, dbrow.Now(), id)
	if _, err := db.ExecContext(ctx, `UPDATE agent_runs SET `+set+`, updated_at = ? WHERE id = ?`, args...); err != nil {
		return err
	}
	if handoff.String != "" {
		hset, hargs := []string{}, []any{}
		switch status {
		case "completed":
			hset, hargs = append(hset, "status = ?"), append(hargs, "completed")
		case "failed", "cancelled":
			hset, hargs = append(hset, "status = ?"), append(hargs, "failed")
		case "running":
			hset, hargs = append(hset, "status = ?"), append(hargs, "accepted")
		}
		if outputSummary != nil {
			hset, hargs = append(hset, "result_summary = ?"), append(hargs, *outputSummary)
		}
		if err := updateHandoffSet(ctx, db, handoff.String, hset, hargs...); err != nil {
			return err
		}
	}
	return refreshMissionStatus(ctx, db, mission)
}

// updateHandoffSet is updateHandoff for a set that may be empty (Drizzle
// still writes updatedAt then).
func updateHandoffSet(ctx context.Context, db *sql.DB, id string, set []string, args ...any) error {
	if len(set) == 0 {
		var mission string
		err := db.QueryRowContext(ctx, `SELECT mission_id FROM agent_handoffs WHERE id = ?`, id).Scan(&mission)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `UPDATE agent_handoffs SET updated_at = ? WHERE id = ?`, dbrow.Now(), id); err != nil {
			return err
		}
		return touchMission(ctx, db, mission)
	}
	return updateHandoff(ctx, db, id, strings.Join(set, ", "), args...)
}
