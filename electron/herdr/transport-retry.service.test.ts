import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HerdrService } from './index';
import { SETTLE_MS, type HerdrTaskStop } from './watch';

// HerdrService's own retry path, end to end against a fake herdr: the stop
// settles (followTask), taskStopped reads the chat's last words, the retry
// waits, sendTransportRetry sends "继续" through sendTask (agent.prompt), and
// every step lands in transport-retries.jsonl.

const PANE = 'w1:p3';
const ECONNRESET = 'API Error: Connection dropped (ECONNRESET). Check your network connection and try again.';
const DROPPED = 'API Error: The response stopped arriving. Check your connection and try again.';
const FINISHED = 'Merged into main and released as v0.4.1245; the release checks out.';

interface Fake {
    svc: HerdrService;
    dataDir: string;
    prompts: { target: string; text: string }[];
    told: HerdrTaskStop[];
    log: () => Record<string, unknown>[];
}

/** A followed chat whose turns end with `turns`, one per stop. */
function fakeHerdr(turns: string[]): Fake {
    const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-retry-'));
    const told: HerdrTaskStop[] = [];
    const svc = new HerdrService({ dataDir, onTaskStopped: stop => told.push(stop) });
    const s = svc as unknown as Record<string, any>;
    let status = 'working';
    let turn = 0;
    const prompts: { target: string; text: string }[] = [];
    s.hub.currentSnapshot = () => ({
        workspaces: [{ workspace_id: 'w1', label: 'alma' }],
        tabs: [{ tab_id: 'w1:t1', workspace_id: 'w1', label: 'release' }],
        panes: [{ pane_id: PANE, tab_id: 'w1:t1', workspace_id: 'w1', agent: 'claude', agent_status: status }],
    });
    s.hub.kick = () => {};
    s.lastReplyOf = async () => turns[turn] ?? null;
    s.stopOf = async (watch: HerdrTaskStop['watch'], st: string) => ({ watch, status: st, lastReply: turns[turn] ?? null, question: null, prompt: null });
    const change = (from: string, to: string) => {
        status = to;
        s.followTask({ pane_id: PANE, from, to });
    };
    // herdr: a prompt starts a turn, which ends a second later with the next of `turns`.
    svc.call = async (method: string, params: any) => {
        if (method !== 'agent.prompt') throw new Error(`unexpected ${method}`);
        prompts.push({ target: params.target, text: params.text });
        turn++;
        change('done', 'working');
        setTimeout(() => change('working', 'done'), 1_000);
        return {};
    };
    svc.watches.watch({ paneId: PANE, threadId: 't1', task: 'Merge and release', workspace: 'alma', workspaceId: 'w1', agent: 'claude' });
    // The first turn ends.
    change('working', 'done');
    const file = path.join(dataDir, 'transport-retries.jsonl');
    const log = () =>
        fs.existsSync(file)
            ? fs
                  .readFileSync(file, 'utf8')
                  .trim()
                  .split('\n')
                  .map(l => JSON.parse(l))
            : [];
    return { svc, dataDir, prompts, told, log };
}

describe('HerdrService: a chat cut off by a dropped connection', () => {
    const session = process.env.ALMA_HERDR_SESSION;
    beforeEach(() => {
        // A herdr session that isn't there: nothing touches real agents.
        process.env.ALMA_HERDR_SESSION = `alma-retry-test-${process.pid}`;
        vi.useFakeTimers();
    });
    afterEach(() => {
        vi.useRealTimers();
        if (session === undefined) delete process.env.ALMA_HERDR_SESSION;
        else process.env.ALMA_HERDR_SESSION = session;
    });

    it('is sent 继续 after 2s and 5s, finishes, and only the finished turn reaches the agent', async () => {
        const f = fakeHerdr([ECONNRESET, DROPPED, FINISHED]);
        // Stop 1 settles (4s), the retry waits 2s, the turn runs 1s; stop 2
        // settles, waits 5s, runs 1s; stop 3 settles.
        await vi.advanceTimersByTimeAsync(SETTLE_MS + 2_000 + 1_000 + SETTLE_MS + 5_000 + 1_000 + SETTLE_MS + 100);
        expect(f.prompts).toEqual([
            { target: PANE, text: '继续' },
            { target: PANE, text: '继续' },
        ]);
        expect(f.told).toHaveLength(1);
        expect(f.told[0].lastReply).toBe(FINISHED);
        expect(f.told[0].transportError).toBeUndefined();
        const log = f.log();
        expect(log.map(l => [l.attempt, l.delayMs ?? null, l.outcome])).toEqual([
            [1, 2_000, 'scheduled'],
            [1, null, 'sent'],
            [2, 5_000, 'scheduled'],
            [2, null, 'sent'],
        ]);
        expect(log[0]).toMatchObject({ pane: PANE, workspace: 'alma', error: ECONNRESET });
        expect(log[2]).toMatchObject({ error: DROPPED });
        if (process.env.HERDR_RETRY_EVIDENCE) fs.copyFileSync(path.join(f.dataDir, 'transport-retries.jsonl'), process.env.HERDR_RETRY_EVIDENCE);
    });

    it('gives up after 5 tries, 2s 5s 15s 30s 60s apart, and the agent is told the last error', async () => {
        const f = fakeHerdr(Array(6).fill(ECONNRESET));
        await vi.advanceTimersByTimeAsync(6 * SETTLE_MS + 5 * 1_000 + 2_000 + 5_000 + 15_000 + 30_000 + 60_000 + 100);
        expect(f.prompts).toHaveLength(5);
        expect(f.told).toHaveLength(1);
        expect(f.told[0].transportError).toEqual({ error: ECONNRESET, retries: 5 });
        const log = f.log();
        expect(log.filter(l => l.outcome === 'scheduled').map(l => l.delayMs)).toEqual([2_000, 5_000, 15_000, 30_000, 60_000]);
        expect(log.at(-1)).toMatchObject({ attempt: 5, outcome: 'gave up: the user is told', error: ECONNRESET });
    });

    it('a chat moved on before the retry gets no 继续 on top of it', async () => {
        const f = fakeHerdr([ECONNRESET, FINISHED]);
        await vi.advanceTimersByTimeAsync(SETTLE_MS + 500);
        // The user typed something in the meantime: working again before the 2s.
        (f.svc as unknown as Record<string, any>).followTask({ pane_id: PANE, from: 'done', to: 'working' });
        await vi.advanceTimersByTimeAsync(10_000);
        expect(f.prompts).toEqual([]);
        expect(f.log().map(l => l.outcome)).toEqual(['scheduled', 'cancelled: working again']);
    });
});
