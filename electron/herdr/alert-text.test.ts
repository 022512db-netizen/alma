import { describe, expect, it } from 'vitest';
import { alertText } from './alert-text';

const snap = {
    workspaces: [{ workspace_id: 'w1', label: 'Eragon_s' }],
    tabs: [
        { tab_id: 't1', label: 'leader', number: 1 },
        { tab_id: 't5', label: '', number: 5 },
    ],
};

describe('alertText', () => {
    it('titles the tab and its task, and says what happened', () => {
        expect(alertText({ tab_id: 't1', workspace_id: 'w1', agent: 'claude', title: 'Slack 浏览器控制' }, snap, 'Finished')).toEqual({
            title: 'leader · Slack 浏览器控制',
            body: 'Finished · Eragon_s',
        });
    });

    it('names an unnamed tab by its number', () => {
        expect(alertText({ tab_id: 't5', workspace_id: 'w1', agent: 'codex', title: 'Fix the build' }, snap, 'Needs your input').title).toBe(
            'Tab 5 · Fix the build'
        );
    });

    it('leaves out a terminal title that only names the agent', () => {
        expect(alertText({ tab_id: 't1', workspace_id: 'w1', agent: 'claude', title: 'Claude Code' }, snap, 'Finished').title).toBe('leader');
        expect(alertText({ tab_id: 't1', workspace_id: 'w1', agent: 'pi', title: 'π - alma' }, snap, 'Finished').title).toBe('leader');
    });

    it('falls back to the space, then the agent, without a tab', () => {
        expect(alertText({ tab_id: 'gone', workspace_id: 'w1', agent: 'claude', title: '' }, snap, 'Finished')).toEqual({
            title: 'Eragon_s',
            body: 'Finished',
        });
        expect(alertText({ tab_id: 'gone', workspace_id: 'gone', agent: 'pi', title: '' }, null, 'Finished').title).toBe('Pi');
    });
    it("names the latest turn over the session's first-turn title", () => {
        expect(alertText({ tab_id: 't1', workspace_id: 'w1', agent: 'claude', title: 'Slack 浏览器控制' }, snap, 'Finished', '通知标题用最新一轮')).toEqual({
            title: '通知标题用最新一轮',
            body: 'Finished · leader · Eragon_s',
        });
    });
});
