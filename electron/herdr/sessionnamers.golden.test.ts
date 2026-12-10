/**
 * The differential golden for what the hub listener does with each
 * snapshot to name the sessions herdr's hooks left unnamed (index.ts
 * nameCodexSessions, nameClaudeSessions with lookForClaudeSessions,
 * namePiSessions; server-go/internal/herdr/sessionnamers.go): every case in
 * testdata/sessionnamers-cases.json fed to the real service's namers, with
 * the three finders answering as the case says and herdr's
 * pane.report_agent_session recorded, a mocked clock and fake timers.
 * `HERDR_GOLDEN_UPDATE=1` writes sessionnamers-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestSessionNamersGolden) compares its
 * own output to the same file, byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

vi.mock('child_process', async importOriginal => {
    const real = await importOriginal<typeof import('child_process')>();
    // No process is run in this test.
    const execFile = (_cmd: string, _args: string[], _opts: unknown, cb: (err: Error | null, stdout: string) => void) => {
        setImmediate(() => cb(new Error('no process is run in this test'), ''));
    };
    return { ...real, default: { ...real, execFile }, execFile };
});

import { HerdrService } from './index';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'sessionnamers-golden.jsonl');

type Json = any;

const ENV_KEYS = [
    'HOME',
    'SHELL',
    'CLAUDE_CONFIG_DIR',
    'CODEX_HOME',
    'ALMA_HERDR_SESSION',
    'ALMA_HERDR_AUTOSTART',
    'ALMA_HERDR_SLEEP',
    'ALMA_HERDR_SHARED_DIR',
    'ALMA_WORKTREES_DIR',
    'XDG_CONFIG_HOME',
    'XDG_STATE_HOME',
    'XDG_DATA_HOME',
    'XDG_CACHE_HOME',
    'XDG_RUNTIME_DIR',
    'HERDR_SESSION',
    'HERDR_SOCKET_PATH',
    'HC_SOCKET',
    'HC_SESSION',
];
const saved: Record<string, string | undefined> = {};

beforeAll(() => {
    for (const k of ENV_KEYS) saved[k] = process.env[k];
    for (const k of ENV_KEYS) delete process.env[k];
    process.env.SHELL = '/usr/bin/false'; // no login shell's variables
    process.env.ALMA_HERDR_AUTOSTART = '0';
    process.env.ALMA_HERDR_SLEEP = '0'; // no sweeps of their own
});

afterAll(() => {
    for (const k of ENV_KEYS) {
        if (saved[k] === undefined) delete process.env[k];
        else process.env[k] = saved[k];
    }
});

/** A fake's answer: {$throw: {message}} throws, {$seq: [...]} answers in turn (the last again), else the value. */
function answerer(table: Record<string, Json> | undefined) {
    const turns: Record<string, number> = {};
    return (key: string): unknown => {
        let a = table?.[key];
        if (a === undefined) return { ok: true };
        if (a && typeof a === 'object' && Array.isArray(a.$seq)) {
            const n = turns[key] ?? 0;
            turns[key] = n + 1;
            a = a.$seq[Math.min(n, a.$seq.length - 1)];
        }
        if (a && typeof a === 'object' && a.$throw) throw new Error(a.$throw.message);
        return a;
    };
}

const flush = async () => {
    for (let i = 0; i < 12; i++) await new Promise(r => setImmediate(r));
};

const list = (v: unknown): Json[] => (Array.isArray(v) ? v : []);

/** What a finder is handed of each pane. */
const unnamedView = (p: Json) => [p.pane_id, p.agent ?? '', p.cwd ?? '', p.foreground_cwd ?? '', p.agent_session?.value ?? ''];

async function runCase(c: Json, dir: string): Promise<unknown> {
    let clock = 1_000_000_000_000;
    const now = vi.spyOn(Date, 'now').mockImplementation(() => clock);
    process.env.HOME = path.join(dir, 'home');
    process.env.CLAUDE_CONFIG_DIR = path.join(dir, 'claude');
    process.env.CODEX_HOME = path.join(dir, 'codex');
    process.env.ALMA_WORKTREES_DIR = path.join(dir, 'worktrees');
    process.env.ALMA_HERDR_SHARED_DIR = path.join(dir, 'shared');
    fs.mkdirSync(process.env.HOME, { recursive: true });
    const dataDir = path.join(dir, 'data');
    fs.mkdirSync(dataDir, { recursive: true });
    const svc = new HerdrService({ dataDir });
    const s = svc as unknown as Record<string, any>;
    s.hub.stop();
    let calls: unknown[] = [];
    const rec = (r: unknown[]) => void calls.push(r);
    const answer = answerer(c.answers);
    const report = answerer(c.report);
    let seen: Record<string, number> = { ...(c.seen ?? {}) };
    s.client.call = async (method: string, params: { pane_id: string }, timeoutMs: number) => {
        rec([method, params, timeoutMs]);
        return report(params.pane_id);
    };
    s.codexSessions = {
        find: (panes: Json[], mayRename: (id: string) => boolean, hooked: (id: string) => boolean) => {
            rec([
                'codex',
                panes.map(p => [
                    p.pane_id,
                    p.cwd ?? '',
                    p.agent ?? '',
                    p.agent_session ? [p.agent_session.agent ?? '', p.agent_session.value ?? ''] : null,
                    p.agent_status ?? '',
                    mayRename(p.pane_id),
                    hooked(p.pane_id),
                ]),
            ]);
            return list(answer('codex')).map(([paneId, sessionId]) => ({ paneId, sessionId }));
        },
    };
    s.claudeSessions = {
        find: async (panes: Json[]) => {
            rec(['claude', panes.map(unnamedView)]);
            const a = answer('claude') as Json;
            const found = (v: unknown) => list(v).map(([paneId, sessionId]) => ({ paneId, sessionId }));
            if (a && typeof a === 'object' && typeof a.$after === 'number') {
                return new Promise(r => setTimeout(() => r(found(a.value)), a.$after));
            }
            return found(a);
        },
    };
    s.piSessions = {
        find: (panes: Json[], at = Date.now()) => {
            rec(['pi', panes.map(p => [...unnamedView(p), p.alma_named ?? '']), at]);
            return list(answer('pi')).map(([paneId, sessionId, agent]) => ({ paneId, sessionId, agent }));
        },
        seenAt: (id: string) => seen[id],
    };
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });

    const steps: unknown[] = [];
    try {
        for (const st of (c.steps ?? []) as Json[]) {
            if (typeof st.now === 'number') {
                clock = st.now;
                continue;
            }
            if (st.seen) {
                seen = { ...seen, ...st.seen };
                continue;
            }
            calls = [];
            if (st.snap !== undefined) {
                // The hub listener's order.
                s.nameCodexSessions(st.snap);
                s.nameClaudeSessions(st.snap);
                s.namePiSessions(st.snap);
            } else if (typeof st.advance === 'number') {
                vi.advanceTimersByTime(st.advance);
            } else {
                throw new Error(`unknown step ${JSON.stringify(st)}`);
            }
            await flush();
            const sorted = calls.map(x => JSON.stringify(x)).sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
            steps.push({
                calls: sorted,
                namedPi: [...s.namedPi.entries()].sort(),
                piSeq: [...s.piSeq.entries()].sort(),
                claudeLook: { running: s.claudeLook.running, again: s.claudeLook.again, timer: s.claudeLook.timer !== null },
            });
        }
    } finally {
        vi.clearAllTimers();
        vi.useRealTimers();
        now.mockRestore();
    }
    return { steps };
}

describe('session namers golden', () => {
    it('matches sessionnamers-golden.jsonl', async () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'sessionnamers-cases.json'), 'utf8')).cases as Json[];
        const root = fs.realpathSync(fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), 'sessionnamers-')));
        const lines: string[] = [];
        try {
            for (let i = 0; i < cases.length; i++) {
                const dir = path.join(root, 'c' + i);
                fs.mkdirSync(dir);
                const out = await runCase(cases[i], dir);
                lines.push(JSON.stringify({ name: cases[i].name, out }));
            }
        } finally {
            fs.rmSync(root, { recursive: true, force: true });
        }
        if (process.env.HERDR_GOLDEN_UPDATE === '1') {
            fs.writeFileSync(GOLDEN, lines.join('\n') + '\n');
            return;
        }
        const want = fs.readFileSync(GOLDEN, 'utf8').trimEnd().split('\n');
        expect(lines.length).toBe(want.length);
        for (let i = 0; i < lines.length; i++) expect(lines[i], cases[i].name).toBe(want[i]);
    });
});
