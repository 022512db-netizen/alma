-- The live-update run TestE2EChatviewCrew lands after the first shots (see
-- crew_seed.sql).
INSERT INTO agent_runs (id, mission_id, task_id, agent_id, agent_name, parent_run_id, spawned_by_handoff_id, execution_mode, status, input_summary, output_summary, created_at, updated_at)
VALUES ('r-4', 'm-a', 'task-r-4', 'reviewer', 'Reviewer', 'r-3', NULL, 'background', 'queued',
 'Review the checklist screen once it builds.', NULL, '2026-10-28T09:43:00.000Z', '2026-10-28T09:43:00.000Z');
UPDATE agent_missions SET updated_at = '2026-10-28T09:43:00.000Z' WHERE id = 'm-a';
