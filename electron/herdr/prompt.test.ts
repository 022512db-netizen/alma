import { describe, expect, it } from 'vitest';

import { looksLikeShellPrompt, permissionPrompt, shellQuestion, trustPrompt } from './prompt';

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

describe('trustPrompt', () => {
    it("finds Claude Code's and Codex's trust-this-folder screens", () => {
        const claude = [
            ' Accessing workspace:',
            '',
            ' /Users/me/code/blog',
            '',
            ' Quick safety check: Is this a project you created or one you trust? (Like your own code, a well-known open',
            ' source project, or work from your team). If not, take a moment to review what\'s in this folder first.',
            '',
            ' ❯ 1. Yes, I trust this folder',
            '   2. No, exit',
            '',
            ' Enter to confirm · Esc to cancel',
        ].join('\n');
        expect(trustPrompt(claude)).toMatch(/^Quick safety check: Is this a project you created or one you trust\?/);
        const codex = ['> Do you trust the contents of this directory? Working with untrusted contents comes with higher risk.', '', '› 1. Yes, continue', '  2. No, quit'].join('\n');
        expect(trustPrompt(codex)).toMatch(/Do you trust the contents of this directory\?/);
    });

    it('ignores other questions and a ready agent', () => {
        expect(trustPrompt(screen)).toBeNull();
        expect(trustPrompt('> Try "fix the trust check in this folder"\n? for shortcuts')).toBeNull();
    });
});

describe('a new shell', () => {
    it('asks a yes/no question its startup waits on', () => {
        expect(shellQuestion('Last login: Mon Nov  9\n[oh-my-zsh] Would you like to update? [Y/n] \n\n')).toBe('[oh-my-zsh] Would you like to update? [Y/n]');
        expect(shellQuestion('Continue? (y/n): ')).toBe('Continue? (y/n):');
        expect(shellQuestion('me@mac app % ')).toBeNull();
        // Answered: the prompt is the bottom line now.
        expect(shellQuestion('[oh-my-zsh] Would you like to update? [Y/n] n\nme@mac app % ')).toBeNull();
    });

    it('ends like a prompt', () => {
        for (const p of ['me@mac app % ', 'user@box:~/app$ ', '❯ ', '➜  app git:(main) ✗ ', 'PS C:\\work> ', 'root@x:/# '])
            expect(looksLikeShellPrompt(`Last login: Mon\n${p}`)).toBe(true);
        expect(looksLikeShellPrompt('Loading nvm...')).toBe(false);
        expect(looksLikeShellPrompt('')).toBe(false);
    });
});
