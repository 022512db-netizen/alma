import Database from 'better-sqlite3';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HerdrService } from './index';

// The sleep sweep quits idle chats' agents. One with a loop still scheduled
// or a goal not yet reached must stay up: its crons and wakeups die with the
// process and its goal stops moving. This runs the real sweep over real
// session files, minute by minute, with herdr faked.

const MIN = 60_000;
const START = Date.parse('2026-11-30T12:00:00Z');
const iso = (ms: number) => new Date(ms).toISOString();

interface Chat {
    pane: string;
    agent: 'claude' | 'codex';
    session: string;
    file: string;
}

function line(file: string, v: unknown) {
    fs.appendFileSync(file, JSON.stringify(v) + '\n');
}
const tool = (at: number, id: string, name: string, input: Record<string, unknown>) => ({
    type: 'assistant',
    timestamp: iso(at),
    message: { role: 'assistant', content: [{ type: 'tool_use', id, name, input }] },
});
const result = (at: number, id: string, content: string) => ({
    type: 'user',
    timestamp: iso(at),
    message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: id, content }] },
});
const goal = (at: number, met: boolean, condition: string) => ({ type: 'attachment', timestamp: iso(at), attachment: { type: 'goal_status', met, sentinel: true, condition } });
const said = (at: number, text: string) => ({ type: 'assistant', timestamp: iso(at), message: { role: 'assistant', content: [{ type: 'text', text }] } });

function fake(dataDir: string, chats: Chat[]) {
    const svc = new HerdrService({ dataDir });
    const s = svc as unknown as Record<string, any>;
    const slept: string[] = [];
    s.hub.currentSnapshot = () => ({
        workspaces: [{ workspace_id: 'w1', label: 'alma', cwd: '/code/alma' }],
        tabs: chats.map(c => ({ tab_id: `t-${c.pane}`, workspace_id: 'w1', label: '' })),
        panes: chats.map(c => ({
            pane_id: c.pane,
            tab_id: `t-${c.pane}`,
            workspace_id: 'w1',
            agent: c.agent,
            agent_status: 'idle',
            agent_session: { agent: c.agent, kind: 'id', value: c.session },
        })),
    });
    s.hub.kick = () => {};
    s.hub.isOnline = () => true;
    // All of them went quiet when the test began.
    s.lastActive = () => START;
    s.waitsOnAnswer = async () => false;
    s.prepareTranscript = async () => {};
    s.transcriptFor = (pane: string) => {
        const c = chats.find(x => x.pane === pane);
        return c ? { transcript: { path: c.file, format: c.agent }, sessionId: c.session } : { error: 'pane_not_found' };
    };
    s.sleepPane = async (pane: string) => {
        slept.push(pane);
        s.sleep.add({ pane_id: pane, tab_id: '', workspace_id: 'w1', agent: 'claude', agent_session: {}, args: [], cwd: null, terminal_title: null, slept_at: Date.now(), asleep: true });
    };
    const herdr = async () => ({});
    svc.call = herdr as HerdrService['call'];
    s.callDirect = herdr;
    return { svc, slept };
}

describe('HerdrService: a loop or goal keeps its chat awake', () => {
    const session = process.env.ALMA_HERDR_SESSION;
    beforeEach(() => {
        process.env.ALMA_HERDR_SESSION = `alma-keep-going-test-${process.pid}`;
        vi.useFakeTimers();
        vi.setSystemTime(new Date(START));
    });
    afterEach(() => {
        vi.useRealTimers();
        if (session === undefined) delete process.env.ALMA_HERDR_SESSION;
        else process.env.ALMA_HERDR_SESSION = session;
    });

    it('sleeps the idle chats and none with a loop or goal, until the loop or goal is over', async () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-keep-going-'));
        const dataDir = path.join(root, 'data');
        fs.mkdirSync(dataDir);
        const codexHome = path.join(root, '.codex');
        const day = path.join(codexHome, 'sessions', '2026', '11', '30');
        fs.mkdirSync(day, { recursive: true });
        const claude = (pane: string) => ({ pane, agent: 'claude' as const, session: `s-${pane}`, file: path.join(root, `${pane}.jsonl`) });
        const chats: Chat[] = [
            claude('plain'),
            claude('wakeup'),
            claude('cron'),
            claude('goal'),
            claude('goal-met'),
            { pane: 'codex-goal', agent: 'codex', session: 'thread-1', file: path.join(day, 'rollout-2026-11-30T12-00-00-thread-1.jsonl') },
        ];
        line(chats[0].file, said(START, 'done'));
        // /loop, self-paced: wakes every 25 minutes and schedules the next.
        line(chats[1].file, tool(START, 'w0', 'ScheduleWakeup', { delaySeconds: 1500, prompt: '/loop check CI' }));
        line(chats[1].file, result(START, 'w0', 'Scheduled'));
        // /loop 15m: a session cron.
        line(chats[2].file, tool(START, 'c1', 'CronCreate', { cron: '*/15 * * * *', prompt: 'check CI', recurring: true }));
        line(chats[2].file, result(START, 'c1', 'Scheduled recurring job 9a1b2c3d (every 15 minutes). Session-only (not written to disk, dies when Claude exits). Auto-expires after 7 days.'));
        line(chats[3].file, goal(START, false, 'all tests pass'));
        line(chats[4].file, goal(START - MIN, false, 'ship it'));
        line(chats[4].file, goal(START, true, 'ship it'));
        line(chats[5].file, { type: 'session_meta', timestamp: iso(START), payload: { id: 'thread-1' } });
        const db = new Database(path.join(codexHome, 'goals_1.sqlite'));
        db.exec(
            'CREATE TABLE thread_goals (thread_id TEXT PRIMARY KEY NOT NULL, goal_id TEXT NOT NULL, objective TEXT NOT NULL, status TEXT NOT NULL, token_budget INTEGER, tokens_used INTEGER NOT NULL DEFAULT 0, time_used_seconds INTEGER NOT NULL DEFAULT 0, created_at_ms INTEGER NOT NULL, updated_at_ms INTEGER NOT NULL)'
        );
        db.pragma('journal_mode = WAL');
        const setGoal = db.prepare("INSERT OR REPLACE INTO thread_goals VALUES ('thread-1', 'g1', 'migrate', ?, NULL, 0, 0, ?, ?)");
        setGoal.run('active', START, START);

        const f = fake(dataDir, chats);
        const run = async (minutes: number, each?: (now: number) => void) => {
            for (let m = 0; m < minutes; m++) {
                await vi.advanceTimersByTimeAsync(MIN);
                each?.(Date.now());
                await f.svc.sweepSleep();
            }
        };
        // The self-paced loop calls ScheduleWakeup again on each wakeup.
        let next = START + 25 * MIN;
        let n = 1;
        const loopGoesOn = (now: number) => {
            if (now < next) return;
            line(chats[1].file, tool(now, `w${n}`, 'ScheduleWakeup', { delaySeconds: 1500 }));
            line(chats[1].file, result(now, `w${n++}`, 'Scheduled'));
            next = now + 25 * MIN;
            setGoal.run('active', START, now); // the Codex goal's row moves as it works
        };

        // Two hours: the 30 minutes of sleep went by four times.
        await run(120, loopGoesOn);
        expect(f.slept.sort()).toEqual(['goal-met', 'plain']);
        // What each chat's Goal chip shows (GET /api/herdr/ongoing).
        const shown = await f.svc.ongoingDetails();
        expect(Object.keys(shown).sort()).toEqual(['codex-goal', 'cron', 'goal', 'wakeup']);
        expect(shown.goal.goal).toMatchObject({ objective: 'all tests pass', status: 'active' });
        expect(shown.wakeup.loop).toMatchObject({ prompt: '/loop check CI', every: 1500, runs: 5 });
        expect(shown.cron.loop).toMatchObject({ cron: '*/15 * * * *', prompt: 'check CI' });
        expect(shown['codex-goal'].goal).toMatchObject({ objective: 'migrate', status: 'active' });
        expect(Object.keys(await f.svc.ongoingDetails('goal'))).toEqual(['goal']);

        // Each ends: the loop stops calling ScheduleWakeup, the cron is deleted, the goals are met.
        const now = Date.now();
        line(chats[1].file, tool(now, 'stop', 'ScheduleWakeup', { stop: true }));
        line(chats[2].file, tool(now, 'd1', 'CronDelete', { id: '9a1b2c3d' }));
        line(chats[2].file, result(now, 'd1', 'Cancelled job 9a1b2c3d.'));
        line(chats[3].file, goal(now, true, 'all tests pass'));
        setGoal.run('complete', START, now);
        await run(5);
        expect(f.slept.sort()).toEqual(['codex-goal', 'cron', 'goal', 'goal-met', 'plain', 'wakeup']);
        db.close();
        fs.rmSync(root, { recursive: true, force: true });
    });
});
