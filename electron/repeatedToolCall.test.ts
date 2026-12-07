import { describe, expect, it } from 'vitest';
import { REPEATED_CALL_MAX, createRepeatedToolCallGuard } from './repeatedToolCall';

const bash = (id: string, command: string, stdout = '', durationMs = 1) => ({
    type: 'tool-Bash',
    toolCallId: id,
    state: 'output-available',
    input: { command },
    output: { stdout, exitCode: 0, durationMs },
});

describe('createRepeatedToolCallGuard (Discord: Jerry)', () => {
    it('stops the same call with the same result, counting across auto-continue', () => {
        const g = createRepeatedToolCallGuard();
        const parts = [];
        for (let i = 0; i < REPEATED_CALL_MAX - 1; i++) {
            parts.push(bash(`c${i}`, 'rm -f out.txt', '', 10 + i));
            expect(g.check(parts)).toBeNull();
        }
        expect(g.check(parts)).toBeNull(); // a later snapshot of the same parts
        const err = g.check([bash('next', 'rm -f out.txt', '', 3)]); // a new stream after auto-continue
        expect(err?.name).toBe('RepeatedToolCallError');
        expect(err?.message).toContain('same Bash call');
        expect(err?.message).not.toMatch(/\d/);
    });

    it('leaves polling whose result moves on, unfinished calls and interleaved calls alone', () => {
        const g = createRepeatedToolCallGuard();
        const parts: unknown[] = [];
        for (let i = 0; i < REPEATED_CALL_MAX * 2; i++) {
            parts.push(bash(`p${i}`, 'gh run view', `step ${i}`));
            parts.push({ type: 'tool-Bash', toolCallId: `s${i}`, state: 'input-available', input: { command: 'ls' } });
        }
        expect(g.check(parts)).toBeNull();
        const h = createRepeatedToolCallGuard();
        const mixed = [];
        for (let i = 0; i < REPEATED_CALL_MAX * 2; i++) mixed.push(bash(`r${i}`, i % (REPEATED_CALL_MAX - 1) === 0 ? 'ls' : 'rm -f out.txt'));
        expect(h.check(mixed)).toBeNull();
    });
});
