/**
 * A subagent continued by hand after it was interrupted finishes outside the
 * parent's turn; its completion must reach the parent thread like a
 * background agent's (Discord: tangcuyu: "当子代理中断之后，再重试继续完成之后，
 * 不会再向主会话发送完成提醒").
 */

import { afterEach, describe, expect, it } from 'vitest';
import { resumedRunWakesParent } from './subagentResumeMode';
import { createTask, getTask, onTaskCompletion, setTaskPersistence, updateTaskResult, updateTaskStatus } from './taskManager';

describe('a continued subagent reports back to the parent thread', () => {
    afterEach(() => setTaskPersistence(null));

    // setupBackgroundTaskResume's listener resumes the thread only for a
    // completion whose record says runInBackground and names the thread.
    function completionSeenByResume(trigger: 'user' | 'startup') {
        setTaskPersistence({ persist() {}, log() {} });
        const original = createTask('build', 'p', 'general-purpose', undefined, undefined, true, { parentThreadId: 'th1' });
        updateTaskResult(original.id, { success: false, result: '', error: 'Generation stopped', completedAt: new Date().toISOString() });
        const resumed = createTask('build', 'p2', 'general-purpose', undefined, original.id, resumedRunWakesParent(trigger), { parentThreadId: 'th1' });
        updateTaskStatus(resumed.id, 'running');
        const seen: string[] = [];
        const off = onTaskCompletion(taskId => {
            const t = getTask(taskId);
            if (taskId === resumed.id && t?.runInBackground && t.parentThreadId) seen.push(t.parentThreadId);
        });
        try {
            updateTaskResult(resumed.id, { success: true, result: 'done', completedAt: new Date().toISOString() });
        } finally {
            off();
        }
        return seen;
    }

    it('Continue on the card: the finished run resumes the thread', () => {
        expect(completionSeenByResume('user')).toEqual(['th1']);
    });

    it('startup recovery: its own recovery turn reads the result, no second wake', () => {
        expect(completionSeenByResume('startup')).toEqual([]);
    });
});
