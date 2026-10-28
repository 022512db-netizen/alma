import { describe, expect, it } from 'vitest';

import { permissionPrompt } from './prompt';

const screen = [
    '╭──────────────────────────────────────────────╮',
    '│ Bash command                                 │',
    '│   rm -rf build                               │',
    '│ Do you want to proceed?                      │',
    '│ ❯ 1. Yes                                     │',
    "│   2. Yes, and don't ask again for rm         │",
    '│   3. No, and tell Claude what to do (esc)    │',
    '╰──────────────────────────────────────────────╯',
    '',
].join('\n');

describe('permissionPrompt', () => {
    it('finds a yes/no question and keeps the screen around it', () => {
        const p = permissionPrompt(screen);
        expect(p?.question).toBe('Do you want to proceed?');
        expect(p?.screen.startsWith('╭')).toBe(true);
        expect(p?.screen.endsWith('╯')).toBe(true);
    });

    it('ignores a question that is not yes/no', () => {
        expect(permissionPrompt('Which one?\n❯ 1. Search\n  2. Sync\n  3. Type something')).toBeNull();
        expect(permissionPrompt('$ ls\n1. Yes')).toBeNull();
    });

    it('cuts the top of a long screen but never the question', () => {
        const long = Array.from({ length: 30 }, (_, i) => `line ${i} ${'x'.repeat(120)}`).join('\n') + '\n' + screen;
        const p = permissionPrompt(long);
        expect(p?.question).toBe('Do you want to proceed?');
        expect(Buffer.byteLength(p!.screen, 'utf8')).toBeLessThanOrEqual(1_500);
        expect(p?.screen).toContain('Do you want to proceed?');
    });
});
