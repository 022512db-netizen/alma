// A pane's latest turn, as the sidebar shows it under the tab's title.

import { describe, expect, it } from 'vitest';
import {
    abbreviateHome,
    claudeLocalCommand,
    compactTokens,
    modelDisplayName,
    parseAgentSettings,
    truncateMiddle,
    commandCount,
    imagePathsIn,
    latestTask,
    noticeEvent,
    parseChatItem,
    parseSnapshot,
    withCommandEchoes,
    type HerdrPane,
} from './models';

const snapshot = (extra: Record<string, unknown>) =>
    parseSnapshot({
        panes: [{ pane_id: 'w1:p1', workspace_id: 'w1', tab_id: 'w1:t1', agent: 'claude', terminal_title_stripped: '✳ Fix the toast', ...extra }],
    });

describe('latestTask', () => {
    it('is the turn title the host sends', () => {
        const [p] = snapshot({ turn_title: 'Sidebar shows the latest task' }).panes;
        expect(p.turnTitle).toBe('Sidebar shows the latest task');
        expect(latestTask(p, 'Fix the toast')).toBe('Sidebar shows the latest task');
    });

    it('is nothing from an older host, or when it only repeats the title', () => {
        expect(latestTask(snapshot({}).panes[0], 'Fix the toast')).toBeNull();
        expect(latestTask(snapshot({ turn_title: 'Fix the toast' }).panes[0], 'Fix the toast')).toBeNull();
    });
});

describe('imagePathsIn', () => {
    it('finds a path after CJK punctuation, and stops at it', () => {
        expect(imagePathsIn('- 全开：/private/tmp/a-b/wide-top.png\n- 半开：/tmp/book.png。')).toEqual(['/private/tmp/a-b/wide-top.png', '/tmp/book.png']);
        expect(imagePathsIn('截图在 `/tmp/a.png`，和 ~/Desktop/b.JPG')).toEqual(['/tmp/a.png', '~/Desktop/b.JPG']);
        expect(imagePathsIn('(/tmp/x.webp)')).toEqual(['/tmp/x.webp']);
    });

    it('leaves URLs, words and other files alone', () => {
        expect(imagePathsIn('https://example.com/a.png and src/b.png and /tmp/a.png.bak and /tmp/notes.txt')).toEqual([]);
    });
});

describe('slash commands Claude Code runs itself (Discord: lazyeo)', () => {
    const pane = (agent: string): HerdrPane => ({
        id: 'w1:p1',
        workspaceID: 'w1',
        tabID: 't1',
        cwd: '/work',
        agent,
        title: null,
        agentStatus: 'idle',
        sessionAgent: agent,
        sessionKind: 'id',
        sessionID: 'sess-1',
    });
    const item = (id: string, kind: string, text: string, command?: string) => parseChatItem({ id, kind, text, command })!;

    it('reads whether a notice is a command or its output', () => {
        expect(item('c1', 'notice', '/skills', 'input').command).toBe('input');
        expect(item('o1', 'notice', 'No skills', 'output').command).toBe('output');
        expect(item('n1', 'notice', 'Interrupted').command).toBeUndefined();
        expect(item('n2', 'notice', 'x', 'bogus').command).toBeUndefined();
    });

    it('names the command Claude Code may keep to the terminal', () => {
        expect(claudeLocalCommand(pane('claude'), '/status')).toBe('status');
        expect(claudeLocalCommand(pane('claude'), '  /Cost  ')).toBe('cost');
        expect(claudeLocalCommand(pane('claude'), '/compact keep the plan')).toBeNull();
        // Claude Code's names for /clear: the new session records them as /clear.
        expect(claudeLocalCommand(pane('claude'), '/new')).toBeNull();
        expect(claudeLocalCommand(pane('claude'), '/reset')).toBeNull();
        expect(claudeLocalCommand(pane('claude'), '/Users/me/notes.md says hi')).toBeNull();
        expect(claudeLocalCommand(pane('claude'), 'hello')).toBeNull();
        expect(claudeLocalCommand(pane('codex'), '/status')).toBeNull();
    });

    it('stands in for a command until the transcript has it', () => {
        const before = [item('u1', 'user', 'hi'), item('a1', 'assistant', 'hello')];
        const echo = {
            id: 'local-command:1',
            name: 'status',
            text: '/status',
            afterID: 'u1',
            countAtSend: commandCount(before, [], 'status'),
            time: new Date(),
        };
        const shown = withCommandEchoes(before, [], [echo]);
        expect(shown.map(i => i.id)).toEqual(['u1', 'local-command:1', 'a1']);
        expect(shown[1]).toMatchObject({ kind: 'notice', command: 'input', onTerminal: true, text: '/status' });
        // The transcript shows the command after all: the stand-in goes.
        const later = [...before, item('c1', 'notice', '/status', 'input')];
        expect(withCommandEchoes(later, [], [echo]).map(i => i.id)).toEqual(['u1', 'a1', 'c1']);
        // A queued one counts as shown too, and output doesn't.
        expect(commandCount(before, [{ id: 'q', text: '/status' }], 'status')).toBe(1);
        expect(commandCount([item('o1', 'notice', '/status', 'output')], [], 'status')).toBe(0);
        expect(commandCount([item('x', 'user', '/statusline on')], [], 'status')).toBe(0);
        // Sent into an empty chat, it leads.
        expect(withCommandEchoes([], [], [{ ...echo, afterID: null }]).map(i => i.id)).toEqual(['local-command:1']);
    });
});

describe('noticeEvent', () => {
    it('reads what Claude Code says about the work it set going', () => {
        expect(noticeEvent('Background command "Run e2e for the fixes on mac1" completed (exit code 0)')).toMatchObject({
            subject: 'command',
            name: 'Run e2e for the fixes on mac1',
            state: 'done',
            exitCode: 0,
        });
        expect(noticeEvent('Background command "vet" failed with exit code 2')).toMatchObject({ state: 'failed', exitCode: 2 });
        expect(noticeEvent('Agent "w36 task card sticky + tools" finished')).toMatchObject({
            subject: 'agent',
            name: 'w36 task card sticky + tools',
            state: 'done',
        });
        expect(noticeEvent('Agent "w38 launch reveal + palette" is waiting on its own background work')).toMatchObject({ state: 'waiting' });
        expect(noticeEvent('Agent "w40" was stopped')).toMatchObject({ state: 'stopped' });
        expect(noticeEvent('Monitor "deploy" fired: build green')).toMatchObject({ subject: 'monitor', state: 'other', rest: 'fired: build green' });
    });

    it('leaves other notices alone', () => {
        expect(noticeEvent('Interrupted')).toBeNull();
        expect(noticeEvent('Context compacted')).toBeNull();
        expect(noticeEvent('Agent "a" finished\nand more')).toBeNull();
    });
});

describe('session info', () => {
    it('names Claude models the way Claude Code does, and leaves other names alone', () => {
        expect(modelDisplayName('claude-opus-5-5')).toBe('Opus 5.5');
        expect(modelDisplayName('claude-fable-5-1')).toBe('Fable 5.1');
        expect(modelDisplayName('claude-haiku-4-5-20251001')).toBe('Haiku 4.5');
        expect(modelDisplayName('claude-opus-4-20250514')).toBe('Opus 4');
        expect(modelDisplayName('claude-sonnet-5-5[1m]')).toBe('Sonnet 5.5 (1M)');
        expect(modelDisplayName('Fable 5.1')).toBe('Fable 5.1');
        expect(modelDisplayName('gpt-6-astra')).toBe('gpt-6-astra');
    });

    it('reads what the computer sends, and what an older one leaves out as null', () => {
        expect(parseAgentSettings(undefined)).toBeNull();
        expect(parseAgentSettings({ model: 'claude-opus-5-5', effort: 'high' })).toEqual({
            model: 'claude-opus-5-5',
            effort: 'high',
            cwd: null,
            gitBranch: null,
            permissionMode: null,
            contextTokens: null,
        });
        expect(parseAgentSettings({ cwd: '/w', gitBranch: '', permissionMode: 'plan', contextTokens: 0 })).toMatchObject({
            cwd: '/w',
            gitBranch: null,
            permissionMode: 'plan',
            contextTokens: null,
        });
    });

    it('shows the home folder as ~, only at a folder boundary', () => {
        expect(abbreviateHome('/Users/me/src/app', '/Users/me')).toBe('~/src/app');
        expect(abbreviateHome('/Users/me', '/Users/me/')).toBe('~');
        expect(abbreviateHome('/Users/meow/app', '/Users/me')).toBe('/Users/meow/app');
        expect(abbreviateHome('/Users/me/app', null)).toBe('/Users/me/app');
        expect(abbreviateHome('C:\\Users\\me\\app', 'C:\\Users\\me')).toBe('~\\app');
    });

    it('cuts a long path in the middle, keeping its end', () => {
        expect(truncateMiddle('~/short', 20)).toBe('~/short');
        const cut = truncateMiddle('~/workspace/projects/some/deeply/nested/folder/alma', 24);
        expect(cut).toHaveLength(24);
        expect(cut.startsWith('~/work')).toBe(true);
        expect(cut.endsWith('folder/alma')).toBe(true);
        expect(cut).toContain('…');
    });

    it('writes token counts compactly', () => {
        expect(compactTokens(950)).toBe('950');
        expect(compactTokens(1000)).toBe('1k');
        expect(compactTokens(1234)).toBe('1.2k');
        expect(compactTokens(135280)).toBe('135k');
        expect(compactTokens(1_200_000)).toBe('1.2M');
    });
});
