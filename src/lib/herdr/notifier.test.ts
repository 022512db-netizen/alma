// What makes a desktop toast for a Herdr agent, and what it says.

import { describe, expect, it, vi } from 'vitest';
import type { AgentStatus, HerdrChatItem, HerdrPane, HerdrSnapshot } from './models';

vi.mock('@/lib/i18n', () => ({
    default: {
        t: (key: string, o?: { n?: number }) =>
            ({ 'herdr.notify.needsYou': 'Needs your input', 'herdr.notify.finished': 'Finished', 'herdr.notify.tab': `Tab ${o?.n}` })[key] ?? key,
    },
}));

const { alertWords, lastWords, needsYouBetween } = await import('./notifier');

const pane = (id: string, agentStatus: AgentStatus, agent: string | null = 'claude'): HerdrPane => ({
    id,
    workspaceID: 'w1',
    tabID: `t-${id}`,
    cwd: null,
    agent,
    title: null,
    agentStatus,
    sessionAgent: null,
    sessionKind: null,
    sessionID: null,
});

const snapshot = (panes: HerdrPane[]): HerdrSnapshot => ({
    version: null,
    workspaces: [{ id: 'w1', label: 'alma', tabCount: panes.length }],
    tabs: panes.map((p, i) => ({ id: p.tabID, workspaceID: 'w1', number: i + 1, label: p.id === 'a' ? 'watch discord' : '', agentStatus: p.agentStatus })),
    panes,
});

describe('needsYouBetween', () => {
    const before = new Map<string, AgentStatus>([
        ['a', 'working'],
        ['b', 'working'],
        ['c', 'idle'],
        ['d', 'done'],
        ['e', 'working'],
    ]);

    it('takes a question, and a turn that finished', () => {
        const s = snapshot([pane('a', 'done'), pane('b', 'blocked'), pane('c', 'done'), pane('d', 'done'), pane('e', 'working'), pane('new', 'blocked')]);
        expect(needsYouBetween(before, s).map(p => p.id)).toEqual(['a', 'b']);
    });

    it('leaves out a pane with no agent', () => {
        expect(needsYouBetween(before, snapshot([pane('a', 'done', null)]))).toEqual([]);
    });
});

describe('alertWords', () => {
    it('names the tab, the space and the computer, and what happened', () => {
        const s = snapshot([pane('a', 'done'), pane('b', 'blocked')]);
        expect(alertWords(s, s.panes[0], 'hq')).toEqual({ title: 'watch discord', subtitle: 'alma · hq', status: 'Finished' });
        expect(alertWords(s, s.panes[1], '')).toEqual({ title: 'Tab 2', subtitle: 'alma', status: 'Needs your input' });
    });

    it('names the latest task when the host has one, with the tab beside the space', () => {
        const s = snapshot([{ ...pane('a', 'done'), turnTitle: 'Toast title is the task' }]);
        expect(alertWords(s, s.panes[0], 'hq')).toEqual({ title: 'Toast title is the task', subtitle: 'watch discord · alma · hq', status: 'Finished' });
    });
});

const item = (kind: HerdrChatItem['kind'], text: string | null, tool?: { name: string; summary: string | null; done: boolean }): HerdrChatItem => ({
    id: Math.random().toString(36),
    kind,
    text,
    from: null,
    summary: null,
    images: [],
    tool: tool ? { id: 't', input: {}, result: null, resultImages: [], isError: false, ...tool } : null,
    queued: false,
    time: null,
});

describe('lastWords', () => {
    it('takes the reply the turn ended on, as plain text', () => {
        const items = [
            item('user', 'ship it'),
            item('assistant', 'Looking.'),
            item('tool', null, { name: 'Bash', summary: 'git push', done: true }),
            item('assistant', '## Done\n\n- Pushed **v0.4.322** to `main`\n- See [the release](https://x.y)\n\n```sh\nnpm version\n```'),
        ];
        expect(lastWords(items)).toBe('Done Pushed v0.4.322 to main See the release');
    });

    it('says what a waiting agent wants to run', () => {
        expect(lastWords([item('assistant', 'I will push.'), item('tool', null, { name: 'Bash', summary: 'git push origin main', done: false })])).toBe(
            'Bash: git push origin main'
        );
    });

    it('has nothing to say when the user spoke last, and cuts a long reply short', () => {
        expect(lastWords([item('assistant', 'old'), item('user', 'new question')])).toBeNull();
        expect(lastWords([item('assistant', 'old'), item('teammate', 'audit done')])).toBeNull();
        const said = lastWords([item('assistant', 'word '.repeat(100))]);
        expect(said!.length).toBeLessThanOrEqual(400);
        expect(said!.endsWith('…')).toBe(true);
    });
});
