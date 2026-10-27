import { describe, expect, it } from 'vitest';
import { shouldResumeAfterRestart } from './startupRecovery';

const now = Date.UTC(2026, 9, 27, 12);
const min = 60 * 1000;
const doneTool = { type: 'tool-Bash', state: 'output-available', input: { command: 'ls' }, output: 'ok' };
const cutTool = { type: 'tool-Bash', state: 'output-error', errorText: 'Interrupted (app restarted)' };

describe('shouldResumeAfterRestart', () => {
    it('resumes a turn killed between steps, after every tool call had finished', () => {
        const lastMessage = { role: 'assistant', parts: [{ type: 'text', text: 'Running tests' }, doneTool] };
        expect(shouldResumeAfterRestart({ wasGenerating: true, updatedAtMs: now - 5 * min, nowMs: now, lastMessage })).toBe(true);
    });

    it('resumes a turn killed while text was streaming, or before the first response arrived', () => {
        expect(
            shouldResumeAfterRestart({
                wasGenerating: true,
                updatedAtMs: now - min,
                nowMs: now,
                lastMessage: { role: 'assistant', parts: [{ type: 'text', text: 'Let me' }] },
            })
        ).toBe(true);
        expect(
            shouldResumeAfterRestart({
                wasGenerating: true,
                updatedAtMs: now - min,
                nowMs: now,
                lastMessage: { role: 'user', parts: [{ type: 'text', text: 'fix it' }] },
            })
        ).toBe(true);
    });

    it('still resumes an interrupted tool call on a thread no longer flagged generating', () => {
        const lastMessage = { role: 'assistant', parts: [cutTool] };
        expect(shouldResumeAfterRestart({ wasGenerating: false, updatedAtMs: now - 10 * min, nowMs: now, lastMessage })).toBe(true);
        expect(shouldResumeAfterRestart({ wasGenerating: false, updatedAtMs: now - 40 * min, nowMs: now, lastMessage })).toBe(false);
    });

    it('leaves finished turns and long-dead generations alone', () => {
        const finished = { role: 'assistant', parts: [doneTool, { type: 'text', text: 'Done.' }] };
        expect(shouldResumeAfterRestart({ wasGenerating: false, updatedAtMs: now - min, nowMs: now, lastMessage: finished })).toBe(false);
        expect(shouldResumeAfterRestart({ wasGenerating: true, updatedAtMs: now - 3 * 60 * min, nowMs: now, lastMessage: finished })).toBe(false);
        expect(shouldResumeAfterRestart({ wasGenerating: true, updatedAtMs: now - min, nowMs: now, lastMessage: null })).toBe(false);
    });
});
