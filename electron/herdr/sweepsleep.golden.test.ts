/**
 * The differential golden for the sleep sweep and agent exits (index.ts
 * sweepSleep, spawnedChats, recheckAwaitingAnswer, recheckGoingOn,
 * noteAgentExits; opened.ts pruneOpened;
 * server-go/internal/herdr/sleepsweep.go): every case in
 * testdata/sweepsleep-cases.json run step by step against a service whose
 * old herdr is a fake that answers as the case says, with `ps` and
 * process.kill fakes (no real process is listed or signalled), the sleep
 * settings, the sweep claim, follows, viewers, transcript checks and last
 * use stubbed from the case's `env` (a `set` step changes it; a `snap` step
 * moves to a snapshot), the shared
 * sleeping.json and the data folder in a temp folder, a sandbox HOME, a
 * mocked clock and timers, and a hub whose kick moves to the case's next
 * snapshot. `HERDR_GOLDEN_UPDATE=1` writes sweepsleep-golden.jsonl;
 * otherwise the output must equal it. The Go test (TestSweepSleepGolden)
 * compares its own output to the same file, byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { HerdrRpcError } from './client';
import { HerdrService } from './index';

const shell = vi.hoisted(() => ({ ps: '' as unknown, record: (_: unknown[]) => {} }));

vi.mock('child_process', async importOriginal => {
    const actual = await importOriginal<typeof import('child_process')>();
    const util = await import('util');
    const run = (cmd: string, args: string[]) => {
        shell.record(['exec', cmd, args]);
        const a = shell.ps as { $throw?: { message: string } } | string;
        if (a && typeof a === 'object' && a.$throw) return { err: new Error(a.$throw.message), out: '' };
        return { err: null, out: String(a ?? '') };
    };
    const execFile = Object.assign(
        (cmd: string, args: string[], ...rest: unknown[]) => {
            const cb = rest.find(x => typeof x === 'function') as (err: Error | null, stdout: string, stderr: string) => void;
            const { err, out } = run(cmd, args);
            setImmediate(() => cb(err, out, ''));
            return {};
        },
        {
            [util.promisify.custom]: async (cmd: string, args: string[]) => {
                const { err, out } = run(cmd, args);
                if (err) throw err;
                return { stdout: out, stderr: '' };
            },
        }
    );
    return { ...actual, default: { ...actual, execFile }, execFile };
});

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'sweepsleep-golden.jsonl');

type Json = any;

const ENV_KEYS = [
    'HOME',
    'SHELL',
    'ALMA_HERDR_SESSION',
    'ALMA_HERDR_AUTOSTART',
    'ALMA_HERDR_SLEEP',
    'ALMA_HERDR_SHARED_DIR',
    'ALMA_WORKTREES_DIR',
    'XDG_CONFIG_HOME',
    'XDG_STATE_HOME',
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

const failure = (e: unknown) => ({ error: e instanceof HerdrRpcError ? { code: e.code, message: e.message } : { message: (e as Error).message } });

/** A fake's answer: {$throw: {code?, message}} throws, {$seq: [...]} answers in turn (the last again), else the value. */
function answerer(table: Record<string, Json> | undefined) {
    const turns: Record<string, number> = {};
    return (method: string): unknown => {
        let a = table?.[method];
        if (a === undefined) return { ok: true };
        if (a && typeof a === 'object' && Array.isArray(a.$seq)) {
            const n = turns[method] ?? 0;
            turns[method] = n + 1;
            a = a.$seq[Math.min(n, a.$seq.length - 1)];
        }
        if (a && typeof a === 'object' && a.$throw) throw a.$throw.code ? new HerdrRpcError(a.$throw.code, a.$throw.message) : new Error(a.$throw.message);
        return a;
    };
}

function filesOf(dir: string): Record<string, string> {
    const out: Record<string, string> = {};
    if (!fs.existsSync(dir)) return out;
    for (const n of fs.readdirSync(dir).sort()) out[n] = fs.readFileSync(path.join(dir, n), 'utf8');
    return out;
}

/** A stub's answer for a pane: a list answers in turn (the last again), else the value; none is false. */
function turns(table: () => Record<string, Json> | undefined) {
    const n: Record<string, number> = {};
    return (id: string): boolean => {
        const a = table()?.[id];
        if (!Array.isArray(a)) return !!a;
        const i = n[id] ?? 0;
        n[id] = i + 1;
        return !!a[Math.min(i, a.length - 1)];
    };
}

function fileOr(file: string): string | null {
    return fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null;
}

async function runCase(c: Json, dir: string): Promise<unknown> {
    let clock = 1_000_000_000_000;
    const now = vi.spyOn(Date, 'now').mockImplementation(() => clock);
    const random = vi.spyOn(Math, 'random').mockImplementation(() => 0.5);
    const logs: string[] = [];
    const log = vi.spyOn(console, 'log').mockImplementation((...a: unknown[]) => void logs.push(a.map(String).join(' ')));
    const warn = vi.spyOn(console, 'warn').mockImplementation((...a: unknown[]) => void logs.push(a.map(String).join(' ')));
    process.env.HOME = path.join(dir, 'home');
    process.env.ALMA_WORKTREES_DIR = path.join(dir, 'worktrees');
    const shared = path.join(dir, 'shared');
    process.env.ALMA_HERDR_SHARED_DIR = shared;
    fs.mkdirSync(process.env.HOME, { recursive: true });
    fs.mkdirSync(shared, { recursive: true });
    const dataDir = path.join(dir, 'data');
    fs.mkdirSync(dataDir, { recursive: true });
    const spawnedFile = path.join(dataDir, 'spawned-chats.json');
    const seenFile = path.join(dataDir, 'agents-seen.json');
    if (c.sleeping !== undefined) fs.writeFileSync(path.join(shared, 'sleeping.json'), c.sleeping);
    if (c.spawned !== undefined) fs.writeFileSync(spawnedFile, c.spawned);
    if (c.seen !== undefined) fs.writeFileSync(seenFile, c.seen);
    shell.ps = c.ps ?? '';
    const svc = new HerdrService({ dataDir });
    const s = svc as unknown as Record<string, any>;
    s.hub.stop();
    logs.length = 0;
    let calls: unknown[] = [];
    let sleeps: number[] = [];
    const old = answerer(c.old);
    s.client = {
        call: async (m: string, p: unknown, ms: number) => {
            calls.push(['old', m, p, ms]);
            return old(m);
        },
    };
    s.core = null;
    s.hub.backends = () => ({ herdr: true, core: false });
    const snaps: Json[] = c.snaps ?? [{ workspaces: [], panes: [] }];
    let at = 0;
    let kicks = 0;
    s.hub.snapshot = snaps[0];
    s.hub.kick = () => {
        kicks++;
        at = Math.min(at + 1, snaps.length - 1);
        s.hub.snapshot = snaps[at];
    };
    s.hub.redecorate = () => {};
    s.agySessionOf = () => undefined;
    const env: Json = { ...(c.env ?? {}) };
    s.archive.settings = () => ({ ...env.prefs });
    s.hub.isOnline = () => env.online !== false;
    s.maySweep = () => {
        calls.push(['maySweep']);
        return env.maySweep !== false;
    };
    s.watches.get = (id: string) => env.follows?.[id];
    s.lastActive = (p: { pane_id: string }) => env.lastActive?.[p.pane_id] ?? null;
    s.atTerminal = (id: string) => (env.atTerminal ?? []).includes(id);
    const waits = turns(() => env.waits);
    const goes = turns(() => env.goesOn);
    s.waitsOnAnswer = async (id: string) => {
        calls.push(['waits', id]);
        return waits(id);
    };
    s.goesOn = async (id: string) => {
        calls.push(['goesOn', id]);
        return goes(id);
    };
    const sets = () => {
        s.viewers = new Map((env.viewers ?? []).map((id: string) => [id, 1]));
        s.closing = new Set(env.closing ?? []);
        s.restarting.clear();
        for (const id of env.restarting ?? []) s.restarting.add(id);
    };
    sets();
    shell.record = r => void calls.push(r);
    const kill = vi.spyOn(process, 'kill').mockImplementation(((pid: number, sig: string) => {
        calls.push(['kill', pid, sig]);
        return true;
    }) as never);
    const out: unknown[] = [];
    const timer = vi.spyOn(globalThis, 'setTimeout').mockImplementation(((fn: () => void, ms: number) => {
        sleeps.push(ms);
        setImmediate(fn);
        return 0;
    }) as never);
    try {
        for (const st of c.steps) {
            if (st.now !== undefined) {
                clock = st.now;
                continue;
            }
            if (st.snap !== undefined) {
                at = st.snap;
                s.hub.snapshot = snaps[at];
                continue;
            }
            if (st.set !== undefined) {
                Object.assign(env, st.set);
                sets();
                continue;
            }
            calls = [];
            sleeps = [];
            let step: Record<string, unknown>;
            try {
                if (st.sweep) step = { n: await s.sweepSleep() };
                else if (st.exits) step = { n: await s.noteAgentExits() };
                else if (st.list) step = {};
                else throw new Error('unknown step ' + JSON.stringify(st));
            } catch (e) {
                step = failure(e);
            }
            step.calls = calls;
            step.sleeps = sleeps;
            step.kicks = kicks;
            step.sleeping = svc.sleep.list();
            step.spawned = fileOr(spawnedFile);
            step.seen = fileOr(seenFile);
            out.push(JSON.parse(JSON.stringify(step)));
        }
        return { steps: out, logs, shared: filesOf(shared) };
    } finally {
        timer.mockRestore();
        kill.mockRestore();
        shell.record = () => {};
        warn.mockRestore();
        log.mockRestore();
        random.mockRestore();
        now.mockRestore();
    }
}

describe.skipIf(process.platform === 'win32')('HerdrService sleep sweep and agent exits golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'sweepsleep-cases.json'), 'utf8')) as { cases: Json[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'sweepsleep-golden-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, async () => {
            const dir = path.join(root, 'c' + i);
            fs.mkdirSync(dir);
            const out = await runCase(c, dir);
            const esc = JSON.stringify(dir).slice(1, -1);
            lines[i] = JSON.stringify({ name: c.name, out }).split(esc).join('@DIR@');
        });
    });
    afterAll(() => {
        fs.rmSync(root, { recursive: true, force: true });
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
