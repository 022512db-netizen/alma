-- Agent crew fixture for TestE2EChatviewCrew and its Electron reference
-- (r1-out/crew/crew-ref.mjs). Missions have no HTTP create route (only the
-- Task tool's agentCrewService writes them), so both insert these rows into
-- the sandbox server's chat_threads.db. __A__/__AROOT__ (plain mission) and
-- __B__/__BROOT__ (sprint harness) are the two threads and their root
-- assistant messages. crew_seed_extra.sql adds the live-update run.
INSERT INTO agent_missions (id, thread_id, root_message_id, title, objective, status, created_at, updated_at)
VALUES ('m-a', '__A__', '__AROOT__', 'Launch checklist app',
 'Ship a **checklist app** for the launch team: research what the team tracks today, design the main screen, then build it.',
 'running', '2026-10-28T09:10:00.000Z', '2026-10-28T09:42:00.000Z');

INSERT INTO agent_handoffs (id, mission_id, from_run_id, to_agent_id, to_agent_name, to_run_id, status, packet, result_summary, created_at, updated_at) VALUES
('h-1', 'm-a', NULL, 'researcher', 'Researcher', 'r-1', 'completed',
 '{"goal":"Find out how the launch team tracks release tasks today","context":[],"constraints":[],"deliverable":"A short list of the fields every checklist item needs","acceptanceCriteria":[],"artifactRefs":[],"writeBack":"summary"}',
 'Items need an owner, a due date, a status and an optional link to the ticket.', '2026-10-28T09:11:00.000Z', '2026-10-28T09:18:00.000Z'),
('h-2', 'm-a', 'r-1', 'designer', 'Designer', 'r-2', 'completed',
 '{"goal":"Design the main checklist screen from the research notes","context":[],"constraints":[],"deliverable":"A layout for the list, the filters and the item editor","acceptanceCriteria":[],"artifactRefs":[],"writeBack":"artifact"}',
 'Two-column layout: grouped list on the left, editor on the right.', '2026-10-28T09:19:00.000Z', '2026-10-28T09:30:00.000Z'),
('h-3', 'm-a', 'r-2', 'engineer', 'Engineer', 'r-3', 'accepted',
 '{"goal":"Build the checklist screen as designed","context":[],"constraints":[],"deliverable":"A working screen wired to local storage","acceptanceCriteria":[],"artifactRefs":[],"writeBack":"patch"}',
 NULL, '2026-10-28T09:31:00.000Z', '2026-10-28T09:42:00.000Z');

INSERT INTO agent_runs (id, mission_id, task_id, agent_id, agent_name, parent_run_id, spawned_by_handoff_id, execution_mode, status, input_summary, output_summary, created_at, updated_at) VALUES
('r-1', 'm-a', 'task-r-1', 'researcher', 'Researcher', NULL, 'h-1', 'foreground', 'completed',
 'Look at how the launch team tracks release tasks and list the fields a checklist item needs.',
 'Every item has an **owner**, a due date, a status (todo, doing, done) and an optional ticket link.', '2026-10-28T09:12:00.000Z', '2026-10-28T09:18:00.000Z'),
('r-2', 'm-a', 'task-r-2', 'designer', 'Designer', 'r-1', 'h-2', 'background', 'completed',
 'Design the main checklist screen: the grouped list, the filters and the item editor.',
 'A two-column layout with the grouped list on the left and the item editor on the right.', '2026-10-28T09:20:00.000Z', '2026-10-28T09:30:00.000Z'),
('r-3', 'm-a', 'task-r-3', 'engineer', 'Engineer', 'r-2', 'h-3', 'background', 'running',
 'Build the checklist screen from the design and keep the items in local storage.',
 NULL, '2026-10-28T09:32:00.000Z', '2026-10-28T09:42:00.000Z');

INSERT INTO agent_missions (id, thread_id, root_message_id, title, objective, status, harness_mode, max_iterations, current_phase, current_sprint_id, created_at, updated_at)
VALUES ('m-b', '__B__', '__BROOT__', 'Checklist app (harness)',
 'Build the checklist app sprint by sprint, each one graded against its contract.',
 'running', 'sprint-harness', 3, 'evaluating', 's-2', '2026-10-28T10:00:00.000Z', '2026-10-28T10:50:00.000Z');

INSERT INTO mission_sprints (id, mission_id, sprint_number, title, description, agent_id, status, created_at, updated_at) VALUES
('s-1', 'm-b', 1, 'Checklist data model', 'Items, owners, due dates and statuses, persisted locally.', 'engineer', 'passed', '2026-10-28T10:02:00.000Z', '2026-10-28T10:30:00.000Z'),
('s-2', 'm-b', 2, 'Checklist screen', 'The grouped list, the filters and the item editor.', 'engineer', 'active', '2026-10-28T10:02:00.000Z', '2026-10-28T10:50:00.000Z'),
('s-3', 'm-b', 3, 'Sharing and export', 'Share a checklist by link and export it as Markdown.', 'engineer', 'pending', '2026-10-28T10:02:00.000Z', '2026-10-28T10:02:00.000Z');

INSERT INTO sprint_contracts (id, sprint_id, version, criteria, status, created_at, updated_at) VALUES
('c-1', 's-1', 1, '[{"id":"c1-1","description":"Items keep owner, due date and status across reloads","threshold":0.8,"weight":1,"source":"user"},{"id":"c1-2","description":"Invalid dates are rejected with a clear message","threshold":0.7,"weight":1,"source":"planner"},{"id":"c1-3","description":"Unit tests cover create, update and delete","threshold":0.7,"weight":1,"source":"planner"}]', 'agreed', '2026-10-28T10:04:00.000Z', '2026-10-28T10:04:00.000Z'),
('c-2', 's-2', 1, '[{"id":"c2-1","description":"Items are grouped by status","threshold":0.8,"weight":1,"source":"user"},{"id":"c2-2","description":"The editor saves on blur","threshold":0.7,"weight":1,"source":"planner"}]', 'agreed', '2026-10-28T10:32:00.000Z', '2026-10-28T10:32:00.000Z');

INSERT INTO sprint_evaluations (id, sprint_id, contract_id, attempt_number, generator_run_id, evaluator_run_id, grades, overall_passed, feedback_summary, created_at, updated_at) VALUES
('e-1', 's-1', 'c-1', 1, 'rb-2', 'rb-3', '[{"criterionId":"c1-1","passed":true,"score":0.9,"feedback":"Items survive a reload."},{"criterionId":"c1-2","passed":false,"score":0.4,"feedback":"February 30 is accepted silently."},{"criterionId":"c1-3","passed":true,"score":0.8,"feedback":"Create and update are covered; delete is thin."}]', 0, 'Reject impossible dates before saving.', '2026-10-28T10:16:00.000Z', '2026-10-28T10:16:00.000Z'),
('e-2', 's-1', 'c-1', 2, 'rb-4', 'rb-5', '[{"criterionId":"c1-1","passed":true,"score":0.95,"feedback":"Items survive a reload."},{"criterionId":"c1-2","passed":true,"score":0.85,"feedback":"Impossible dates are rejected with a message."},{"criterionId":"c1-3","passed":true,"score":0.9,"feedback":"All three operations are covered."}]', 1, 'All criteria pass.', '2026-10-28T10:30:00.000Z', '2026-10-28T10:30:00.000Z');

INSERT INTO agent_runs (id, mission_id, task_id, agent_id, agent_name, parent_run_id, spawned_by_handoff_id, execution_mode, status, input_summary, output_summary, harness_role, sprint_id, attempt_number, created_at, updated_at) VALUES
('rb-1', 'm-b', 'task-rb-1', 'planner', 'Planner', NULL, NULL, 'foreground', 'completed', 'Split the checklist app into sprints with contracts.', 'Three sprints: data model, screen, sharing.', 'planner', NULL, NULL, '2026-10-28T10:01:00.000Z', '2026-10-28T10:02:00.000Z'),
('rb-2', 'm-b', 'task-rb-2', 'engineer', 'Engineer', 'rb-1', NULL, 'background', 'completed', 'Build the checklist data model.', 'Model and storage done.', 'generator', 's-1', 1, '2026-10-28T10:05:00.000Z', '2026-10-28T10:12:00.000Z'),
('rb-3', 'm-b', 'task-rb-3', 'evaluator', 'Evaluator', 'rb-1', NULL, 'background', 'completed', 'Grade sprint 1 against its contract.', 'Date validation fails.', 'evaluator', 's-1', 1, '2026-10-28T10:13:00.000Z', '2026-10-28T10:16:00.000Z'),
('rb-4', 'm-b', 'task-rb-4', 'engineer', 'Engineer', 'rb-1', NULL, 'background', 'completed', 'Fix date validation for sprint 1.', 'Impossible dates are rejected.', 'generator', 's-1', 2, '2026-10-28T10:18:00.000Z', '2026-10-28T10:26:00.000Z'),
('rb-5', 'm-b', 'task-rb-5', 'evaluator', 'Evaluator', 'rb-1', NULL, 'background', 'completed', 'Grade sprint 1 again.', 'All criteria pass.', 'evaluator', 's-1', 2, '2026-10-28T10:27:00.000Z', '2026-10-28T10:30:00.000Z'),
('rb-6', 'm-b', 'task-rb-6', 'engineer', 'Engineer', 'rb-1', NULL, 'background', 'completed', 'Build the checklist screen.', 'Screen built.', 'generator', 's-2', 1, '2026-10-28T10:33:00.000Z', '2026-10-28T10:45:00.000Z'),
('rb-7', 'm-b', 'task-rb-7', 'evaluator', 'Evaluator', 'rb-1', NULL, 'background', 'running', 'Grade sprint 2 against its contract.', NULL, 'evaluator', 's-2', 1, '2026-10-28T10:46:00.000Z', '2026-10-28T10:50:00.000Z');
