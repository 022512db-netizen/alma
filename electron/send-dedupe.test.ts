import { describe, expect, it } from 'vitest';
import { SendDedupe, sendOptimisticId } from './send-dedupe';

describe('sendOptimisticId', () => {
    const user = { role: 'user', parts: [] };
    it('is the id of a plain new message', () => {
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: 'optimistic-1795488528634' } })).toBe('optimistic-1795488528634');
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: ' o1 ' } })).toBe('o1');
    });
    it('is null for retries, edits, regenerates and frames with no id', () => {
        const meta = { optimisticId: 'o1' };
        expect(sendOptimisticId({ userMessage: user })).toBeNull();
        expect(sendOptimisticId({ userMessageMetadata: meta })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: meta, retryOfMessageId: 'm1' })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: meta, replaceMessageId: 'm1' })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: meta, regenerate: true })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: 7 } })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: '  ' } })).toBeNull();
        expect(sendOptimisticId({ userMessage: user, userMessageMetadata: { optimisticId: 'x'.repeat(201) } })).toBeNull();
    });
});

describe('SendDedupe', () => {
    it('takes a send once per thread, until forgotten or past the TTL', () => {
        let now = 1000;
        const d = new SendDedupe(60_000, () => now);
        expect(d.has('t1', 'o1')).toBe(false);
        d.take('t1', 'o1');
        expect(d.has('t1', 'o1')).toBe(true);
        expect(d.has('t2', 'o1')).toBe(false); // per thread
        d.forget('t1', 'o1');
        expect(d.has('t1', 'o1')).toBe(false);
        d.take('t1', 'o1');
        now += 60_001;
        expect(d.has('t1', 'o1')).toBe(false);
    });
    it('stays bounded', () => {
        const d = new SendDedupe();
        for (let i = 0; i < 6000; i++) d.take('t', `o${i}`);
        expect(d.has('t', 'o5999')).toBe(true);
        expect(d.has('t', 'o0')).toBe(false);
    });
});
