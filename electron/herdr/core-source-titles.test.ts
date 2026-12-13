import { describe, expect, it } from 'vitest';
import { titleProgramChanged } from './core-source';

// A spinner turning in an agent's title is no new program: on Windows each
// title change asked for the process list (X: @soidasoidakenvx).
describe('titleProgramChanged', () => {
    it('ignores a spinner frame', () => {
        expect(titleProgramChanged('⠋ agy', '⠙ agy')).toBe(false);
        expect(titleProgramChanged('✳ Fix the login bug', '✶ Fix the login bug')).toBe(false);
        expect(titleProgramChanged('Thinking.', 'Thinking...')).toBe(false);
        expect(titleProgramChanged(undefined, '')).toBe(false);
    });
    it('sees another program', () => {
        expect(titleProgramChanged('pwsh', 'agy')).toBe(true);
        expect(titleProgramChanged('C:\\Users\\me\\proj', '✳ Claude Code')).toBe(true);
        expect(titleProgramChanged('', 'agy')).toBe(true);
    });
});
