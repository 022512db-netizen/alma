import { describe, expect, it } from 'vitest';
import { currentLlmSession, goCallSession, runInLlmSession, subagentSessionId, withSessionHeader } from './llm-session';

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

    it("reads a Go bridge call's chat from its body", () => {
        expect(goCallSession({ threadId: 't1' })).toBe('t1');
        expect(goCallSession({ parentThreadId: 'p1' })).toBe('p1');
        expect(goCallSession({ op: 'call', req: { threadId: 'r1' } })).toBe('r1');
        expect(goCallSession({ threadId: '' })).toBeUndefined();
        expect(goCallSession(null)).toBeUndefined();
    });

    it('names a session of its own for each subagent run (Discord: Swann)', () => {
        expect(subagentSessionId('t1', 'task-a')).toBe('t1:subagent:task-a');
        expect(subagentSessionId('t1', 'task-b')).not.toBe(subagentSessionId('t1', 'task-a'));
        expect(subagentSessionId(undefined, 'task-a')).toBe('subagent:task-a');
        expect(withSessionHeader({ 'x-service-tier': 'priority' }, subagentSessionId('t1', 'task-a'))).toEqual({
            'x-service-tier': 'priority',
            'x-session-id': 't1:subagent:task-a',
        });
    });
});
