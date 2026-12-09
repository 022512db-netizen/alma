/**
 * The differential golden for the Go port of HerdrCoreSource's pi, omp and
 * Codex session finding (server-go/internal/herdr/coresessions.go): every
 * case in testdata/coresessions-cases.json run through HerdrCoreSource's
 * findSessions and sessionOf, step by step, with a fake hc, Codex finder,
 * other machines, process list, clock, process.kill and `ps`/PowerShell.
 * `HERDR_GOLDEN_UPDATE=1` writes coresessions-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestCoreSessionsGolden) compares its
 * own output to the same file, byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it, vi } from 'vitest';
import type { CoreTerminal } from './core-snapshot';
import { HerdrCoreSource, type ProcessInfo } from './core-source';

// No `ps` or PowerShell is ever run: each ask is kept, and answered by the step.
const asks = vi.hoisted(() => ({ list: [] as { pid: string; cb: (err: Error | null, out: string) => void }[] }));
vi.mock('child_process', async importOriginal => {
    const real = await importOriginal<typeof import('child_process')>();
    const execFile = (_cmd: string, args: string[], _opts: unknown, cb: (err: Error | null, out: string) => void) => {
        asks.list.push({ pid: args[args.length - 1].replace(/^.*-Id (\d+) .*$/, '$1'), cb });
        return {} as never;
    };
    return { ...real, default: { ...real, execFile }, execFile };
});

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'coresessions-golden.jsonl');

type Ps = [number, number, number, string, string[]?][];

interface MachineStep {
    looked?: boolean;
    codex?: [string, string][];
    pi?: [string, string, string?][];
    probes?: [string, string][];
    piSessions?: Record<string, string>;
    claude?: Record<string, string>;
    agy?: Record<string, string>;
}

interface Step {
    now: number;
    ps?: Ps;
    dead?: number[];
    screens?: Record<string, string>;
    files?: Record<string, string>;
    mtimes?: Record<string, number>;
    remove?: string[];
    launch?: [string, string, number | null][];
    codex?: [string, string][];
    machines?: Record<string, MachineStep>;
    /** Answers to the oldest `ps`/PowerShell asks still open: [stdout, failed]. */
    ages?: [string, boolean][];
    terminals: CoreTerminal[];
}

interface Case {
    name: string;
    files?: Record<string, string>;
    mtimes?: Record<string, number>;
    windows?: boolean;
    machines?: string[];
    steps: Step[];
}

/** Every "@DIR@" in a case's strings as the case's folder. */
function fill<T>(v: T, dir: string): T {
    if (typeof v === 'string') return v.split('@DIR@').join(dir) as T;
    if (Array.isArray(v)) return v.map(x => fill(x, dir)) as T;
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x, dir)])) as T;
    return v;
}

/** A file's mtime when the case gives none: the same on every run. */
const DEFAULT_MTIME = 1_000_000_100;

function write(dir: string, files: Record<string, string> = {}, mtimes: Record<string, number> = {}): void {
    for (const [rel, text] of Object.entries(files)) {
        const p = path.join(dir, rel);
        fs.mkdirSync(path.dirname(p), { recursive: true });
        fs.writeFileSync(p, text);
        if (!(rel in mtimes)) fs.utimesSync(p, DEFAULT_MTIME, DEFAULT_MTIME);
    }
    for (const [rel, s] of Object.entries(mtimes)) fs.utimesSync(path.join(dir, rel), s, s);
}

function sorted<K, V>(m: Map<K, V>, f: (v: V) => unknown): Record<string, unknown> {
    const keys = [...m.keys()].map(k => [String(k), k] as const).sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
    return Object.fromEntries(keys.map(([s, k]) => [s, f(m.get(k)!)]));
}

async function run(c: Case, dir: string): Promise<unknown> {
    write(dir, c.files, c.mtimes);
    asks.list = [];

    let step: Step = c.steps[0];
    let ps: Ps = [];
    const procsOf = (rows: Ps) => {
        const procs = new Map<number, ProcessInfo>();
        for (const [pid, ppid, start, command, argv] of rows) procs.set(pid, argv ? { ppid, start, command, argv } : { ppid, start, command });
        return procs;
    };
    let screens: Record<string, string> = {};
    let reads: string[] = [];
    let labels: unknown[] = [];
    let calls: unknown[] = [];
    const client = {
        call: (method: string, params: { terminal: string; labels?: Record<string, string> }) => {
            if (method === 'terminal.read') {
                reads.push(params.terminal);
                const text = screens[params.terminal];
                return text === 'throw' ? Promise.reject(new Error('gone')) : Promise.resolve({ text: text ?? '' });
            }
            if (method === 'terminal.label') {
                labels.push([params.terminal, params.labels]);
                return Promise.resolve({});
            }
            return Promise.reject(new Error('unexpected ' + method));
        },
    };
    type Pane = { pane_id: string; cwd: string | null; agent: string | null; agent_session: { agent: string; value: string } | null; agent_status: string | null };
    const paneOf = (p: Pane) => [p.pane_id, p.cwd ?? null, p.agent ?? null, p.agent_session ? [p.agent_session.agent, p.agent_session.value] : null, p.agent_status ?? null];
    const codex = {
        find: (panes: Pane[], _r: unknown, _h: unknown, held: Set<string>) => {
            calls.push(['codex', '', panes.map(paneOf), [...held].sort()]);
            return (step.codex ?? []).map(([paneId, sessionId]) => ({ paneId, sessionId }));
        },
    };
    const src = new HerdrCoreSource(client as never, {
        home: dir,
        claudeConfigDirs: () => [],
        // A look that asks for the list again gets the one the step set.
        processes: () => Promise.resolve(procsOf(ps)),
        platform: c.windows ? 'win32' : 'linux',
        codex: codex as never,
    });
    const s = src as any;
    const spec = (name: string): MachineStep => step.machines?.[name] ?? {};
    for (const name of c.machines ?? []) {
        s.machines.set(name, {
            get looked() {
                return !!spec(name).looked;
            },
            codex: {
                find: (panes: Pane[], _r: unknown, _h: unknown, held: Set<string>) => {
                    calls.push(['codex', name, panes.map(paneOf), [...held].sort()]);
                    return (spec(name).codex ?? []).map(([paneId, sessionId]) => ({ paneId, sessionId }));
                },
            },
            piFind: (
                panes: (Pane & { pid: number | null; argv?: string[]; launched: string | null; ext: string | null })[],
                heldBy: (kind: string, id: string) => string | undefined
            ) => {
                const probes = (spec(name).probes ?? []).map(([kind, id]) => heldBy(kind, id) ?? null);
                calls.push([
                    'pi',
                    name,
                    panes.map(p => [p.pane_id, p.agent ?? null, p.cwd ?? null, p.pid ?? null, p.argv ?? null, p.agent_session?.value ?? null, p.launched ?? null, p.ext ?? null]),
                    probes,
                ]);
                return (spec(name).pi ?? []).map(([paneId, value, by]) => ({ paneId, value, ...(by ? { by } : {}) }));
            },
            piSession: (pid: number, localId: string) => spec(name).piSessions?.[`${pid}|${localId}`] ?? null,
            claudeSession: (pid: number) => {
                const id = spec(name).claude?.[String(pid)];
                return id ? { id } : null;
            },
            agySession: (address: string) => spec(name).agy?.[address] ?? null,
        });
    }
    const now = vi.spyOn(Date, 'now').mockImplementation(() => step.now);
    const kill = vi.spyOn(process, 'kill').mockImplementation(((pid: number) => {
        if (step.dead?.includes(pid)) throw Object.assign(new Error('ESRCH'), { code: 'ESRCH' });
        return true;
    }) as never);
    const out: unknown[] = [];
    try {
        for (const raw of c.steps) {
            step = raw;
            if (step.ps) {
                ps = step.ps;
                const procs = procsOf(ps);
                const children = new Map<number, number[]>();
                for (const [pid, p] of procs) children.set(p.ppid, [...(children.get(p.ppid) ?? []), pid]);
                s.processes = procs;
                s.children = children;
            }
            screens = { ...screens, ...(step.screens ?? {}) };
            reads = [];
            labels = [];
            calls = [];
            const asked = asks.list.length;
            for (const rel of step.remove ?? []) fs.rmSync(path.join(dir, rel), { force: true });
            write(dir, step.files, step.mtimes);
            for (const [pane, id, shell] of step.launch ?? []) s.piLaunched.set(pane, { id, at: step.now, shell, pid: null, held: false });
            const terminals = step.terminals;
            s.findSessions(terminals);
            const each = terminals.map(t => {
                const agent: string | null = s.agentOf(t);
                return { address: t.address, agent, session: src.sessionOf(t, agent), labels: t.labels ?? null };
            });
            await new Promise(r => setImmediate(r));
            const newAsks = asks.list.slice(asked).map(a => Number(a.pid));
            for (const [stdout, failed] of step.ages ?? []) {
                const a = asks.list.shift();
                if (a) a.cb(failed ? new Error('failed') : null, stdout);
            }
            out.push({
                reads,
                labels,
                asks: newAsks,
                calls,
                terminals: each,
                pi: sorted(s.pi as Map<string, number>, v => v),
                starts: sorted(s.piStarts as Map<number, number | null>, v => v),
                pending: [...(s.piStartsPending as Set<number>)].sort((a, b) => a - b),
                screens: sorted(s.piScreens as Map<string, { at: number; fresh: boolean; since: number | null }>, v => [v.at, v.fresh, v.since]),
                left: sorted(s.piLeft as Map<string, { pid: number | null; id: string; from: number }>, v => [v.pid, v.id, v.from]),
                prev: sorted(s.piPrev as Map<string, { pid: number | null; id: string }>, v => [v.pid, v.id]),
                launched: sorted(s.piLaunched as Map<string, { id: string; at: number; shell: number | null; pid: number | null; held: boolean }>, v => [
                    v.id,
                    v.at,
                    v.shell,
                    v.pid,
                    v.held,
                ]),
                watchFrom: s.piWatchFrom,
                holders: sorted(s.piHolders as Map<string, string>, v => v),
            });
        }
    } finally {
        now.mockRestore();
        kill.mockRestore();
    }
    return out;
}

describe('core-source pi, omp and Codex sessions golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'coresessions-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'coresessions-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, async () => {
            const dir = path.join(root, 'c' + i);
            fs.mkdirSync(dir);
            const out = await run(fill(c, dir), dir);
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
