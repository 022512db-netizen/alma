import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

import { afterEach, describe, expect, it, vi } from 'vitest';

import { activityState, HerdrLiveActivity, type HerdrActivityPush } from './live-activity';

const snap = (statuses: (string | null)[]) => ({
    workspaces: [{ workspace_id: 'w1', label: 'alma' }],
    tabs: statuses.map((_, i) => ({ tab_id: `t${i}`, label: i === 1 ? 'fix tests' : '', number: i + 1 })),
    panes: statuses.map((s, i) => ({ pane_id: `p${i}`, tab_id: `t${i}`, workspace_id: 'w1', agent: s === null ? null : 'claude', agent_status: s })),
});

describe('activityState', () => {
    it('counts and shows the agent waiting on the user first', () => {
        expect(activityState(snap(['working', 'blocked', null, 'done']))).toEqual({
            working: 1,
            blocked: 1,
            workspace: 'alma',
            agent: 'Claude',
            title: 'fix tests',
            status: 'blocked',
            agents: [
                { title: 'fix tests', workspace: 'alma', agent: 'Claude', status: 'blocked' },
                { title: 'Tab 1', workspace: 'alma', agent: 'Claude', status: 'working' },
            ],
        });
        expect(activityState(snap(['working'])).title).toBe('Tab 1');
        expect(activityState(null)).toMatchObject({ working: 0, blocked: 0, status: 'idle', agents: [] });
    });

    it('names a pane after its latest turn, in place of the tab', () => {
        const state = activityState(snap(['working', 'blocked']), new Map([['p1', '通知标题用最新一轮']]));
        expect(state.title).toBe('通知标题用最新一轮');
        expect(state.agents[1].title).toBe('Tab 1');
    });

    it("takes the latest turn from the snapshot's panes too", () => {
        const s = snap(['working']) as { panes: Record<string, unknown>[] };
        s.panes[0].turn_title = 'Live Activity 显示任务简介';
        expect(activityState(s).title).toBe('Live Activity 显示任务简介');
    });
});

describe('HerdrLiveActivity', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-la-'));
    afterEach(() => vi.useRealTimers());

    it("pushes a pane's turn title when it arrives", () => {
        const sent: HerdrActivityPush[] = [];
        let now = 1_000_000;
        const la = new HerdrLiveActivity(
            path.join(dir, 't.json'),
            p => sent.push(p),
            () => (now += 10_000)
        );
        la.register({ token: 'cd'.repeat(40), environment: 'production' }, snap(['working']));
        la.setTurnTitle('p0', 'Fix the build');
        la.setTurnTitle('p0', 'Fix the build'); // unchanged: nothing more
        expect(sent).toHaveLength(2);
        expect((sent[1].payload.aps as { 'content-state': { title: string } })['content-state'].title).toBe('Fix the build');
    });

    it('pushes changes, holds a burst back and ends with the agents', () => {
        vi.useFakeTimers();
        const sent: HerdrActivityPush[] = [];
        const file = path.join(dir, 'a.json');
        const la = new HerdrLiveActivity(file, p => sent.push(p));
        la.update(snap(['working']));
        expect(sent).toHaveLength(0); // no token yet

        la.register({ token: 'ab'.repeat(40), environment: 'production' }, snap(['working']));
        expect(sent).toHaveLength(1);
        expect(sent[0].priority).toBe(5);
        expect(new HerdrLiveActivity(file, () => {}).active).toBe(true);

        la.update(snap(['working'])); // same state
        la.update(snap(['working', 'working'])); // too soon: waits
        expect(sent).toHaveLength(1);
        vi.advanceTimersByTime(3_000);
        expect(sent).toHaveLength(2);
        expect((sent[1].payload.aps as { 'content-state': { working: number } })['content-state'].working).toBe(2);

        la.update(snap(['working', 'blocked'])); // waiting on the user: at once
        expect(sent).toHaveLength(3);
        expect(sent[2].priority).toBe(10);

        vi.advanceTimersByTime(3_000);
        la.update(snap(['idle', 'done']));
        expect((sent[3].payload.aps as { event: string }).event).toBe('end');
        expect(la.active).toBe(false);
        expect(fs.existsSync(file)).toBe(false);
    });

    it('forgets only its own token', () => {
        const la = new HerdrLiveActivity(path.join(dir, 'b.json'), () => {});
        la.register({ token: 'cd'.repeat(40), environment: 'development' }, snap(['working']));
        la.unregister('ef'.repeat(40));
        expect(la.active).toBe(true);
        la.unregister('cd'.repeat(40));
        expect(la.active).toBe(false);
    });

    it('ends at once when nothing is at work', () => {
        const sent: HerdrActivityPush[] = [];
        const la = new HerdrLiveActivity(path.join(dir, 'c.json'), p => sent.push(p));
        la.register({ token: 'cd'.repeat(40), environment: 'production' }, null);
        expect((sent[0].payload.aps as { event: string }).event).toBe('end');
        expect(la.active).toBe(false);
    });
});
