/**
 * A message sent while the turn waits on a foreground Task is a steer, and a
 * steer waits for the turn's next step — which a foreground Task holds until
 * the subagent ends. The reported case (Discord, 2026-11-22): delegating to
 * `developer` left every new message on "thinking" until the developer was
 * done. A steer now moves the run to the background and the turn answers.
 */

import { afterEach, describe, expect, it } from 'vitest';
import { PROMOTED_TASK_MESSAGE, promoteForegroundTasks, runPromotable, setPendingSteerProbe, timeoutPromotedTaskMessage } from './foregroundTaskPromotion';
import { SteeringQueues } from '../generation-registry';
import { createTask, getTask, markTaskRunInBackground, onTaskCompletion, setTaskPersistence, updateTaskResult, updateTaskStatus } from './taskManager';

type Result = { success: boolean; result: string };

function deferred<T>() {
    let resolve!: (v: T) => void;
    const promise = new Promise<T>(r => (resolve = r));
    return { promise, resolve };
}

const tick = () => new Promise(r => setTimeout(r, 0));

afterEach(() => setPendingSteerProbe(null));

describe('foreground Task promotion', () => {
    it('a steer answers the Task call at once; the run goes on', async () => {
        const run = deferred<Result>();
        let promotedCalls = 0;
        const outcome = runPromotable('th1', 'task1', run.promise, () => {
            promotedCalls++;
            return true;
        });
        await tick();
        expect(promoteForegroundTasks('th1')).toEqual(['task1']);
        await expect(outcome).resolves.toEqual({ promoted: true });
        expect(promotedCalls).toBe(1);
        // Promoted once: the registry let it go.
        expect(promoteForegroundTasks('th1')).toEqual([]);
        run.resolve({ success: true, result: 'done' });
    });

    it('a run that ends first answers with its result and leaves the registry', async () => {
        const run = deferred<Result>();
        const outcome = runPromotable('th1', 'task1', run.promise, () => true);
        run.resolve({ success: true, result: 'done' });
        await expect(outcome).resolves.toEqual({ promoted: false, value: { success: true, result: 'done' } });
        expect(promoteForegroundTasks('th1')).toEqual([]);
    });

    it('a run that has already finished is not promoted', async () => {
        const run = deferred<Result>();
        const outcome = runPromotable('th1', 'task1', run.promise, () => false);
        await tick();
        expect(promoteForegroundTasks('th1')).toEqual([]);
        run.resolve({ success: false, result: '' });
        await expect(outcome).resolves.toEqual({ promoted: false, value: { success: false, result: '' } });
    });

    it("another thread's steer leaves the run alone", async () => {
        const run = deferred<Result>();
        const outcome = runPromotable('th1', 'task1', run.promise, () => true);
        await tick();
        expect(promoteForegroundTasks('th2')).toEqual([]);
        run.resolve({ success: true, result: 'r' });
        await expect(outcome).resolves.toMatchObject({ promoted: false });
    });

    it('without a thread (a subagent’s own Task call) nothing can promote it', async () => {
        const run = deferred<Result>();
        const outcome = runPromotable(undefined, 'task1', run.promise, () => true);
        await tick();
        expect(promoteForegroundTasks('th1')).toEqual([]);
        run.resolve({ success: true, result: 'r' });
        await expect(outcome).resolves.toMatchObject({ promoted: false });
    });

    it('a steer queued before the run started promotes it on the spot', async () => {
        setPendingSteerProbe(threadId => threadId === 'th1');
        const run = deferred<Result>();
        await expect(runPromotable('th1', 'task1', run.promise, () => true)).resolves.toEqual({ promoted: true });
        run.resolve({ success: true, result: 'r' });
    });

    it('the steering queue promotes when a steer is queued, not when it is drained', async () => {
        const q = new SteeringQueues<{ id: string }>();
        const seen: string[] = [];
        q.onQueued(threadId => seen.push(threadId));
        q.set('th1', [{ id: 'm1' }]);
        q.set('th1', []); // the fold's leftover: nothing waits
        q.delete('th1');
        expect(seen).toEqual(['th1']);

        const run = deferred<Result>();
        q.onQueued(threadId => promoteForegroundTasks(threadId));
        const outcome = runPromotable('th1', 'task1', run.promise, () => true);
        await tick();
        q.set('th1', [{ id: 'm2' }]);
        await expect(outcome).resolves.toEqual({ promoted: true });
        run.resolve({ success: true, result: 'r' });
    });

    it('the answer tells the model to read the new message, and how the result comes back', () => {
        expect(PROMOTED_TASK_MESSAGE).toMatch(/background/);
        expect(PROMOTED_TASK_MESSAGE).toMatch(/resumes automatically/);
        expect(PROMOTED_TASK_MESSAGE).toMatch(/TaskOutput \(block: true\)/);
    });

    it('timeout promotion resolves with timedOut=true and returns taskId + TaskOutput(block: true) instructions', async () => {
        const run = deferred<Result>();
        let promotedCalls = 0;
        const outcome = runPromotable('th-to', 'agent-99', run.promise, () => {
            promotedCalls++;
            return true;
        });
        await tick();
        expect(promoteForegroundTasks('th-to', 'timeout')).toEqual(['agent-99']);
        await expect(outcome).resolves.toEqual({ promoted: true, timedOut: true });
        expect(promotedCalls).toBe(1);
        const msg = timeoutPromotedTaskMessage('agent-99');
        expect(msg).toContain('taskId: "agent-99"');
        expect(msg).toContain('TaskOutput(task_id: "agent-99", block: true)');
        expect(msg).toMatch(/resumes automatically/);
        run.resolve({ success: true, result: 'done' });
    });
});

describe('a promoted task completes as a background one', () => {
    afterEach(() => setTaskPersistence(null));

    it('its completion carries runInBackground and the parent thread, which resume the turn', () => {
        setTaskPersistence({ persist() {}, log() {} });
        const task = createTask('d', 'p', 'general-purpose', undefined, undefined, false, { parentThreadId: 'th1' });
        updateTaskStatus(task.id, 'running');
        expect(getTask(task.id)?.runInBackground).toBeFalsy();
        markTaskRunInBackground(task.id);
        const seen: Array<{ background?: boolean; thread?: string }> = [];
        // setupBackgroundTaskResume's listener reads these off the record.
        const off = onTaskCompletion(taskId => {
            const t = getTask(taskId);
            if (taskId === task.id) seen.push({ background: t?.runInBackground, thread: t?.parentThreadId });
        });
        try {
            updateTaskResult(task.id, { success: true, result: 'done', completedAt: new Date().toISOString() });
        } finally {
            off();
        }
        expect(seen).toEqual([{ background: true, thread: 'th1' }]);
    });
});
