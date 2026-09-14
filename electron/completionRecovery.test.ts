import { describe, expect, it } from 'vitest';
import { CompletionRecovery, type CompletionStop } from './completionRecovery';

const unfinished: CompletionStop = {
    aborted: false,
    finishReason: 'tool-calls',
    calledOtherTools: true,
    calledCompletion: false,
    hasFinalAnswer: false,
};

describe('completion recovery production policy', () => {
    it('three prepareStep reminders do not consume any recovery attempts', () => {
        const recovery = new CompletionRecovery();
        expect([1, 2, 3, 4].map(() => recovery.takeStepReminder())).toEqual([true, true, true, false]);
        expect(recovery.retryCount).toBe(0);
        for (let attempt = 1; attempt <= 3; attempt++) {
            expect(recovery.shouldRetry(unfinished)).toBe(true);
            expect(recovery.startRetry()).toBe(attempt);
        }
        expect(recovery.shouldRetry(unfinished)).toBe(false);
    });
    it.each([
        { aborted: true },
        { finishReason: 'error' },
        { finishReason: 'content-filter' },
        { calledCompletion: true },
        { hasFinalAnswer: true },
        { calledOtherTools: false },
    ])('does not invent another turn for %j', patch => {
        expect(new CompletionRecovery().shouldRetry({ ...unfinished, ...patch })).toBe(false);
    });
    it.each(['stop', 'tool-calls', 'unknown', 'length'])('recovers a tool-only stop %s', finishReason => {
        expect(new CompletionRecovery().shouldRetry({ ...unfinished, finishReason })).toBe(true);
    });
});
