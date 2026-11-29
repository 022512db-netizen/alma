import { describe, expect, it } from 'vitest';
import { conversationChronology, isUserParticipation } from './conversationTime';
import { isRecoveryInjected, isRecoveryText } from './recoveryMessage';

const envelope =
    '[System: The app was restarted while you were in the middle of a task. Your previous generation was interrupted.\nLast tools: Bash: {"command":"cd ~/workspace && go test ./..."}\nPlease review what you were doing and continue where you left off.]';
const user = (text: string) => ({ role: 'user', parts: [{ type: 'text', text }] });

describe('startup-recovery injections', () => {
    it('are recognised by the mark the server writes now', () => {
        expect(isRecoveryInjected(user(envelope), { source: 'recovery', automated: true, isRecoveryInjected: true })).toBe(true);
        expect(isRecoveryInjected(user('reworded later'), { isRecoveryInjected: true })).toBe(true);
    });

    it('are recognised by source alone (rows from 2026-09 on)', () => {
        expect(isRecoveryInjected(user('anything'), { source: 'recovery', automated: true })).toBe(true);
    });

    it('fall back to the fixed envelope for rows that carry no metadata', () => {
        expect(isRecoveryInjected(user(envelope), {})).toBe(true);
        expect(isRecoveryInjected(user('[System: The app was restarted mid-task. 1 interrupted subagent(s) were resumed]'))).toBe(true);
        expect(isRecoveryInjected({ role: 'user', content: envelope })).toBe(true);
    });

    it('never catch the user, the assistant, or a quote of the envelope', () => {
        expect(isRecoveryInjected(user('hello'), { source: 'app' })).toBe(false);
        expect(isRecoveryInjected(user(`why did I see ${envelope}`))).toBe(false);
        expect(isRecoveryInjected({ role: 'assistant', parts: [{ type: 'text', text: envelope }] }, { source: 'recovery' })).toBe(false);
        expect(isRecoveryText(undefined)).toBe(false);
    });

    it('are not the user taking part in the conversation (chronology, time clues)', () => {
        const at = (createdAt: string, text: string, metadata = {}) => ({ createdAt, metadata, message: user(text) });
        const rows = [at('2026-11-28T10:00:00Z', 'run the tests'), at('2026-11-29T13:28:00Z', envelope), at('2026-11-29T13:29:00Z', 'x', { source: 'recovery' })];
        expect(rows.map(isUserParticipation)).toEqual([true, false, false]);
        expect(conversationChronology(rows).lastUserMessageAt).toBe('2026-11-28T10:00:00.000Z');
    });
});
