/**
 * Who continued an interrupted subagent (resumeSubagentTaskById).
 *
 * - `user`: the subagent card's Continue (POST /api/agents/tasks/:id/resume),
 *   after the parent's turn has ended. The run is a background one: its
 *   completion resumes the parent thread (setupBackgroundTaskResume), as a
 *   `run_in_background` agent's does. It used to be created as a foreground
 *   task, so the listener skipped it and the parent never learned the work
 *   was done (Discord: tangcuyu).
 * - `startup`: recovery after a restart. The recovery turn that follows
 *   (resumeInterruptedTask) reads the result itself; waking the thread as
 *   well would answer twice.
 */
export type SubagentResumeTrigger = 'user' | 'startup';

export function resumedRunWakesParent(trigger: SubagentResumeTrigger): boolean {
    return trigger === 'user';
}
