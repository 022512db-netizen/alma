import { describe, expect, it } from 'vitest';
import { isAcpProgressTick } from './acp-progress-tick';

describe('isAcpProgressTick (Discord: xiaoyumuxi)', () => {
    it("is Claude Code's tool_progress forwarded as a bare in_progress update", () => {
        expect(
            isAcpProgressTick({
                sessionUpdate: 'tool_call_update',
                toolCallId: 'toolu_01BFopsyFt2Muax6D6jMj6Pc',
                status: 'in_progress',
                _meta: { claudeCode: { toolName: 'Bash', toolResponse: { elapsedTimeSeconds: 30 } } },
            })
        ).toBe(true);
    });

    it('keeps an update that carries anything the chat shows', () => {
        const base = { sessionUpdate: 'tool_call_update', toolCallId: 't1', status: 'in_progress' };
        expect(isAcpProgressTick({ ...base, title: 'Bash' })).toBe(false);
        expect(isAcpProgressTick({ ...base, rawInput: { command: 'ls' } })).toBe(false);
        expect(isAcpProgressTick({ ...base, content: [{ type: 'content', content: { type: 'text', text: 'x' } }] })).toBe(false);
        expect(isAcpProgressTick({ ...base, status: 'completed' })).toBe(false);
        expect(isAcpProgressTick({ ...base, status: 'failed' })).toBe(false);
        expect(isAcpProgressTick({ sessionUpdate: 'tool_call', toolCallId: 't1' })).toBe(false);
        expect(isAcpProgressTick({ ...base, _meta: { claudeCode: { toolResponse: { isAsync: true } } } })).toBe(false);
        expect(isAcpProgressTick(null)).toBe(false);
    });
});
