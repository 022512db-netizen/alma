import { describe, expect, it } from 'vitest';
import { currentLlmSession, runInLlmSession, withSessionHeader } from './llm-session';

describe('llm-session', () => {
    it('carries the chat through async work', async () => {
        const seen = await runInLlmSession('t1', async () => {
            await new Promise(r => setTimeout(r, 1));
            return currentLlmSession();
        });
        expect(seen).toBe('t1');
        expect(currentLlmSession()).toBeUndefined();
    });

    it('adds x-session-id only when none is set', () => {
        expect(withSessionHeader({ a: '1' }, 't1')).toEqual({ a: '1', 'x-session-id': 't1' });
        expect(withSessionHeader(undefined, 't1')).toEqual({ 'x-session-id': 't1' });
        const own = { 'X-Session-Id': 'mine' };
        expect(withSessionHeader(own, 't1')).toBe(own);
        const none = { a: '1' };
        expect(withSessionHeader(none, undefined)).toBe(none);
    });
});
