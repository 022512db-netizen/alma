import { describe, expect, it } from 'vitest';
import type { UIMessage } from 'ai';
import { messagesToFoldInOnRetry, regenerateRetryTarget, sliceBeforeRetriedMessage } from './retryResume';

const msg = (id: string, role: UIMessage['role'], parts: UIMessage['parts'] = [{ type: 'text', text: id }]): UIMessage => ({ id, role, parts }) as UIMessage;

describe('sliceBeforeRetriedMessage', () => {
    it('drops the retried message and everything after it', () => {
        const rows = [{ id: 'u1' }, { id: 'a1' }, { id: 'u2' }, { id: 'a2' }];
        expect(sliceBeforeRetriedMessage(rows, 'u2').map(r => r.id)).toEqual(['u1', 'a1']);
    });

    it('is a no-op without a retry target, or when the target is gone', () => {
        const rows = [{ id: 'u1' }, { id: 'a1' }];
        expect(sliceBeforeRetriedMessage(rows)).toBe(rows);
        expect(sliceBeforeRetriedMessage(rows, null)).toBe(rows);
        expect(sliceBeforeRetriedMessage(rows, 'nope')).toBe(rows);
    });

    it('never slices the thread down to nothing', () => {
        const rows = [{ id: 'u1' }, { id: 'a1' }];
        expect(sliceBeforeRetriedMessage(rows, 'u1').map(r => r.id)).toEqual(['u1', 'a1']);
    });
});

describe('messagesToFoldInOnRetry', () => {
    it('returns the assistant work the interrupted attempt already persisted', () => {
        // The shape the bug produced: the prompt array holds only the user
        // message, while the database also holds the 149-step partial turn.
        const known = new Set(['u1']);
        const fresh = [
            msg('u1', 'user'),
            msg('a-partial', 'assistant', [
                { type: 'text', text: 'inspecting the repo' },
                { type: 'tool-Bash', toolCallId: 'Bash_0', state: 'input-available', input: { command: 'ls' } },
            ] as unknown as UIMessage['parts']),
        ];
        const added = messagesToFoldInOnRetry(known, fresh);
        expect(added.map(m => m.id)).toEqual(['a-partial']);
    });

    it('folds in nothing when the database has nothing new', () => {
        const fresh = [msg('u1', 'user'), msg('a1', 'assistant')];
        expect(messagesToFoldInOnRetry(new Set(['u1', 'a1']), fresh)).toEqual([]);
    });

    it('skips an empty assistant row rather than sending an empty content block', () => {
        const fresh = [msg('u1', 'user'), msg('a-empty', 'assistant', [])];
        expect(messagesToFoldInOnRetry(new Set(['u1']), fresh)).toEqual([]);
    });

    it('accumulates across successive retries', () => {
        const fresh = [msg('u1', 'user'), msg('a-1st', 'assistant'), msg('a-2nd', 'assistant')];
        const afterFirst = new Set(['u1', 'a-1st']);
        expect(messagesToFoldInOnRetry(afterFirst, fresh).map(m => m.id)).toEqual(['a-2nd']);
    });
});

describe('regenerateRetryTarget', () => {
    it('retries the in-flight assistant row when a regenerate lands on a live turn', () => {
        expect(regenerateRetryTarget({ regenerate: true, generating: true, inflightMessageStorageId: 't--a1' })).toBe('t--a1');
    });

    it('has nothing to replace on an idle thread or before the live turn wrote its row', () => {
        expect(regenerateRetryTarget({ regenerate: true, generating: false, inflightMessageStorageId: 't--a1' })).toBeNull();
        expect(regenerateRetryTarget({ regenerate: true, generating: true, inflightMessageStorageId: null })).toBeNull();
    });

    it('leaves plain turns and explicit retries/edits alone', () => {
        expect(regenerateRetryTarget({ generating: true, inflightMessageStorageId: 't--a1' })).toBeNull();
        expect(regenerateRetryTarget({ regenerate: true, retryOfMessageId: 't--a0', generating: true, inflightMessageStorageId: 't--a1' })).toBeNull();
        expect(regenerateRetryTarget({ regenerate: true, replaceMessageId: 't--u0', generating: true, inflightMessageStorageId: 't--a1' })).toBeNull();
    });
});
