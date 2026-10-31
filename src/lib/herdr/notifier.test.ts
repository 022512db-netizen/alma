// What makes a desktop toast for a Herdr agent, and what it says.

import { describe, expect, it, vi } from 'vitest';
import type { AgentStatus, HerdrPane, HerdrSnapshot } from './models';

vi.mock('@/lib/i18n', () => ({
    default: {
        t: (key: string, o?: { n?: number }) =>
            ({ 'herdr.notify.needsYou': 'Needs your input', 'herdr.notify.finished': 'Finished', 'herdr.notify.tab': `Tab ${o?.n}` })[key] ?? key,
    },
}));

const { alertWords, needsYouBetween } = await import('./notifier');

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
    it('names the tab, then what happened, the space and the computer', () => {
        const s = snapshot([pane('a', 'done'), pane('b', 'blocked')]);
        expect(alertWords(s, s.panes[0], 'hq')).toEqual({ title: 'watch discord', body: 'Finished · alma · hq' });
        expect(alertWords(s, s.panes[1], '')).toEqual({ title: 'Tab 2', body: 'Needs your input · alma' });
    });
});
