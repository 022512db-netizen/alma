import { describe, expect, it } from 'vitest';
import type { PlanUpdateBroadcast } from '@/services/planApiClient';
import { isPlanUpdateForThread } from './usePlanWeave';

function update(threadId: string | null, ownerThreadId: string | undefined, exists = true): PlanUpdateBroadcast {
    return {
        threadId,
        workspacePath: '/workspace',
        snapshot: {
            exists,
            workspacePath: '/workspace',
            ownerThreadId,
            tasks: [],
            current: null,
            openFeedback: null,
            progress: { done: 0, total: 0 },
        },
    };
}

describe('isPlanUpdateForThread', () => {
    it('accepts an owned update only for its exact thread', () => {
        expect(isPlanUpdateForThread(update('thread-a', 'thread-a'), 'thread-a')).toBe(true);
        expect(isPlanUpdateForThread(update('thread-a', 'thread-a'), 'thread-b')).toBe(false);
    });

    it('does not use a shared workspace as a match', () => {
        expect(isPlanUpdateForThread(update('thread-a', 'thread-b'), 'thread-a')).toBe(false);
        expect(isPlanUpdateForThread(update(null, 'thread-a'), 'thread-a')).toBe(false);
    });

    it('accepts deletion for the addressed thread so stale progress clears', () => {
        expect(isPlanUpdateForThread(update('thread-a', undefined, false), 'thread-a')).toBe(true);
    });
});
