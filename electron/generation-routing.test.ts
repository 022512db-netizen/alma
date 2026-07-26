import { describe, it, expect } from 'vitest';
import { shouldAttemptSteerFold } from './generation-routing';

describe('shouldAttemptSteerFold (never race a running generation)', () => {
    it('folds a plain user message (the concurrent-generation / "reply in previous bubble" bug)', () => {
        // A user generate_response mid-turn must attempt to fold into the running
        // turn, not start a second concurrent generation.
        expect(shouldAttemptSteerFold({ hasUserMessage: true })).toBe(true);
        expect(shouldAttemptSteerFold({ hasUserMessage: true, retryOfMessageId: null, replaceMessageId: null })).toBe(true);
    });

    it('does not fold a retry — retries legitimately branch the message tree', () => {
        expect(shouldAttemptSteerFold({ hasUserMessage: true, retryOfMessageId: 'msg-1' })).toBe(false);
    });

    it('does not fold an edit/replace — replaces legitimately branch the tree', () => {
        expect(shouldAttemptSteerFold({ hasUserMessage: true, replaceMessageId: 'msg-2' })).toBe(false);
    });

    it('does not fold when there is no user message (retry-from-DB / automated continuation)', () => {
        expect(shouldAttemptSteerFold({ hasUserMessage: false })).toBe(false);
    });
});
