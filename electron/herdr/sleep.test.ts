import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';

import { backgroundWork, FOLLOWED_AWAKE_MS, followKeepsAwake, HerdrSleep, parsePs, pickSleepable, sideFolderMtime, sleepLimit, wakeTarget, type SleepingPane } from './sleep';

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

    it('takes each chat by its own idle time, and leaves one with none awake', () => {
        // 'a' idle 90 min, 'fresh' idle 10 min.
        const snap = { panes: [pane('a'), pane('fresh'), pane('never')] };
        const idleMsOf = (p: { pane_id: string }) => (p.pane_id === 'fresh' ? 5 * 60_000 : p.pane_id === 'never' ? null : 120 * 60_000);
        expect(pickSleepable(snap, policy({ idleMsOf })).map(c => c.pane.pane_id)).toEqual(['fresh']);
    });
});

// psiKENT: the Claude Code processes Alma started for tasks stayed up after
// the tasks were done, 98 of them. A chat Alma opened for a task quits its
// agent soon after the task is over; the user's own chats keep the usual wait.
describe('sleepLimit', () => {
    const rule = (over: Partial<Parameters<typeof sleepLimit>[1]> = {}) => ({
        sleepMs: 30 * 60_000,
        reapMs: 10 * 60_000,
        spawned: new Set(['alma', 'followed']),
        followed: (id: string) => id === 'followed',
        ...over,
    });

    it("quits Alma's own chats sooner once nobody follows their task", () => {
        expect(sleepLimit('alma', rule())).toBe(10 * 60_000);
        // The task is still followed (not confirmed over): the usual wait.
        expect(sleepLimit('followed', rule())).toBe(30 * 60_000);
        // The user's own chat: never the shorter one.
        expect(sleepLimit('mine', rule())).toBe(30 * 60_000);
    });

    it('never makes a chat wait longer than the usual sleep', () => {
        expect(sleepLimit('alma', rule({ reapMs: 60 * 60_000 }))).toBe(30 * 60_000);
    });

    it('turns off on its own, and works with sleeping off', () => {
        expect(sleepLimit('alma', rule({ reapMs: null }))).toBe(30 * 60_000);
        expect(sleepLimit('alma', rule({ sleepMs: null }))).toBe(10 * 60_000);
        expect(sleepLimit('mine', rule({ sleepMs: null }))).toBeNull();
        expect(sleepLimit('followed', rule({ sleepMs: null }))).toBeNull();
    });

    it('a follow keeps its chat awake only while the task moves', () => {
        const now = 10 * FOLLOWED_AWAKE_MS;
        expect(followKeepsAwake(undefined, now)).toBe(false);
        expect(followKeepsAwake({ startedAt: now - 1_000 }, now)).toBe(true);
        expect(followKeepsAwake({ startedAt: 0, activeAt: now - FOLLOWED_AWAKE_MS + 1_000 }, now)).toBe(true);
        // A follow never stopped, idle for hours, no longer holds the agent up.
        expect(followKeepsAwake({ startedAt: 0, activeAt: now - FOLLOWED_AWAKE_MS }, now)).toBe(false);
        expect(followKeepsAwake({ startedAt: now - 3 * FOLLOWED_AWAKE_MS }, now)).toBe(false);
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

describe('background work keeps a chat awake', () => {
    // The agent (100) started 2 h ago with an MCP server and a language
    // server beside it; later it left a dev server and a subagent running.
    const ps = parsePs(
        [
            '  100     50    02:00:05 claude --resume abc',
            '  101    100    02:00:03 node /x/playwright-mcp/cli.js',
            '  102    101       10:00 chrome --headless',
            '  103    100    01:59:50 typescript-language-server --stdio',
            '  104    100    1-00:00:00 older than the agent (clock skew)',
            '  110    100       12:00 /bin/zsh -c pnpm dev',
            '  111    110       11:59 node vite',
            '  120    100       03:00 claude -p review the diff',
            '  200      1       01:00 unrelated',
        ].join('\n')
    );

    it('parses ps etime', () => {
        expect(ps.find(p => p.pid === 100)?.age).toBe(7_205);
        expect(ps.find(p => p.pid === 104)?.age).toBe(86_400);
    });

    it('counts what the agent started after its first half minute, not its helpers', () => {
        const left = backgroundWork(ps, [100]).map(p => p.pid);
        expect(left).toEqual([110, 111, 120]);
    });

    it('an idle agent with only its helpers has none', () => {
        expect(backgroundWork(ps.filter(p => p.pid < 110 || p.pid === 200), [100])).toEqual([]);
    });

    it('a second foreground process is work the agent runs now', () => {
        const fg = parsePs('  100  50  02:00:05 omp\n  130  100  00:05 bash -c make test');
        expect(backgroundWork(fg, [130, 100]).map(p => p.pid)).toEqual([130]);
    });

    it("omp's workers are not work, what runs under them and its subagents are", () => {
        const omp = parsePs(
            [
                '  100  50  02:00:00 bun /x/omp --resume s',
                '  101  100  01:00:00 bun /x/cli.js __omp_worker_js_eval_process',
                '  102  100  01:00:00 bun /x/cli.js __omp_worker_shell_process',
                '  103  102     05:00 python -m http.server',
                '  104  100     01:00 bun /x/cli.js __omp_worker_subagent',
                '  105  104     00:30 bash -c go test ./...',
            ].join('\n')
        );
        expect(backgroundWork(omp, [100]).map(p => p.pid)).toEqual([103, 104]);
        expect(backgroundWork(omp.filter(p => p.pid < 103), [100])).toEqual([]);
    });

    it('unknown pids know nothing', () => {
        expect(backgroundWork(ps, [999])).toEqual([]);
    });

    it("reads the newest write in the session's side folder", () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-side-'));
        const file = path.join(dir, 's1.jsonl');
        fs.writeFileSync(file, '');
        expect(sideFolderMtime(file)).toBe(0);
        fs.mkdirSync(path.join(dir, 's1', 'subagents'), { recursive: true });
        const sub = path.join(dir, 's1', 'subagents', 'agent-a.jsonl');
        fs.writeFileSync(sub, '{}');
        const t = new Date(Date.now() + 60_000);
        fs.utimesSync(sub, t, t);
        expect(Math.round(sideFolderMtime(file) / 1000)).toBe(Math.round(t.getTime() / 1000));
    });
});
