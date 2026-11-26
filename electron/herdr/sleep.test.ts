import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';

import { HerdrSleep, pickSleepable, wakeTarget, type SleepingPane } from './sleep';

const tmp = () => path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-sleep-')), 'sleeping.json');

const entry = (over: Partial<SleepingPane> = {}): SleepingPane => ({
    pane_id: 'p1',
    tab_id: 't1',
    workspace_id: 'w1',
    agent: 'claude',
    agent_session: { agent: 'claude', kind: 'id', value: 's1' },
    args: ['--model', 'opus'],
    cwd: '/proj',
    terminal_title: 'Fix the bug',
    slept_at: 1,
    asleep: true,
    ...over,
});

describe('HerdrSleep', () => {
    it('shows a sleeping pane as its agent, idle, with its title', () => {
        const s = new HerdrSleep(null);
        s.add(entry());
        expect(s.overlay('p1', { agent: null })).toEqual({
            overlay: {
                agent: 'claude',
                agent_status: 'idle',
                agent_session: { agent: 'claude', kind: 'id', value: 's1' },
                sleeping: true,
                terminal_title_stripped: 'Fix the bug',
            },
            woke: false,
        });
        expect(s.overlay('p2', { agent: null })).toEqual({ overlay: null, woke: false });
    });

    it('says a pane woke once an agent runs in it again', () => {
        const s = new HerdrSleep(null);
        s.add(entry());
        expect(s.overlay('p1', { agent: 'claude' })).toEqual({ overlay: null, woke: true });
    });

    it('leaves a pane going to sleep alone while its agent still runs, and covers it once it quit', () => {
        const s = new HerdrSleep(null);
        s.add(entry({ asleep: false }));
        expect(s.overlay('p1', { agent: 'claude' })).toEqual({ overlay: null, woke: false });
        expect(s.overlay('p1', { agent: null }).overlay?.sleeping).toBe(true);
    });

    it('keeps sleeping panes across restarts, but not one that never finished going to sleep', () => {
        const file = tmp();
        const s = new HerdrSleep(file);
        s.add(entry());
        s.add(entry({ pane_id: 'p2', asleep: false }));
        const again = new HerdrSleep(file);
        expect(again.list().map(p => p.pane_id)).toEqual(['p1']);
        expect(again.get('p1')).toEqual(entry());
        again.prune(new Set());
        expect(new HerdrSleep(file).list()).toEqual([]);
    });
});

describe('pickSleepable', () => {
    const pane = (id: string, over: Record<string, unknown> = {}) => ({
        pane_id: id,
        tab_id: `t-${id}`,
        workspace_id: 'w1',
        agent: 'claude',
        agent_status: 'idle',
        agent_session: { agent: 'claude', kind: 'id', value: `s-${id}` },
        ...over,
    });
    const policy = (over: Partial<Parameters<typeof pickSleepable>[1]> = {}) => ({
        idleMs: 30 * 60_000,
        now: 100 * 60_000,
        perSweep: 10,
        lastActive: (p: { pane_id: string }) => (p.pane_id === 'fresh' ? 90 * 60_000 : p.pane_id === 'older' ? 0 : 10 * 60_000),
        keep: (p: { pane_id: string }) => p.pane_id === 'kept',
        ...over,
    });

    it('picks idle chats, the longest idle first, and leaves the rest awake', () => {
        const snap = {
            panes: [
                pane('a'),
                pane('older', { agent_status: 'done' }),
                pane('fresh'),
                pane('busy', { agent_status: 'working' }),
                pane('asks', { agent_status: 'blocked' }),
                pane('kept'),
                pane('focused', { focused: true }),
                pane('shell', { agent: null }),
                pane('agy', { agent: 'agy', agent_session: { agent: 'agy', value: 'x' } }),
                pane('nosession', { agent_session: null }),
                pane('asleep', { sleeping: true }),
                pane('split1', { tab_id: 'ts' }),
                pane('split2', { tab_id: 'ts' }),
            ],
        };
        expect(pickSleepable(snap, policy()).map(c => c.pane.pane_id)).toEqual(['older', 'a']);
        expect(pickSleepable(snap, policy({ perSweep: 1 })).map(c => c.pane.pane_id)).toEqual(['older']);
    });

    it('skips a chat whose last use is unknown', () => {
        expect(pickSleepable({ panes: [pane('a')] }, policy({ lastActive: () => null }))).toEqual([]);
    });
});

describe('wakeTarget', () => {
    it('names the pane a call types into', () => {
        expect(wakeTarget('agent.prompt', { target: 'p1', text: 'hi' })).toBe('p1');
        expect(wakeTarget('pane.send_text', { pane_id: 'p2', text: 'x' })).toBe('p2');
        expect(wakeTarget('pane.send_keys', { pane_id: 'p3', keys: ['enter'] })).toBe('p3');
        expect(wakeTarget('pane.get', { pane_id: 'p1' })).toBeNull();
        expect(wakeTarget('pane.read', { pane_id: 'p1' })).toBeNull();
    });
});
