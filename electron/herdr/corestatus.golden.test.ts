/**
 * The differential golden for the Go port of HerdrCoreSource's statuses
 * (server-go/internal/herdr/corestatus.go): every case in
 * testdata/corestatus-cases.json run through HerdrCoreSource's
 * noticeTitles, dropLeftStatus, findSessions and inferStatus, in the order
 * snapshot() runs them, step by step, with a fake hc, Codex finder, process
 * list, clock and process.kill. `HERDR_GOLDEN_UPDATE=1` writes
 * corestatus-golden.jsonl; otherwise the output must equal it. The Go test
 * (TestCoreStatusGolden) compares its own output to the same file, byte for
 * byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it, vi } from 'vitest';
import type { CoreTerminal } from './core-snapshot';
import { HerdrCoreSource, type ProcessInfo } from './core-source';

// No `ps` or PowerShell is ever run.
vi.mock('child_process', async importOriginal => {
    const real = await importOriginal<typeof import('child_process')>();
    const execFile = () => {
        throw new Error('no process is run in this test');
    };
    return { ...real, default: { ...real, execFile }, execFile };
});

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'corestatus-golden.jsonl');

type Ps = [number, number, number, string, string[]?][];

interface Step {
    now: number;
    ps?: Ps;
    dead?: number[];
    screens?: Record<string, string>;
    files?: Record<string, string>;
    mtimes?: Record<string, number>;
    remove?: string[];
    codex?: [string, string][];
    terminals: CoreTerminal[];
}

interface Case {
    name: string;
    files?: Record<string, string>;
    mtimes?: Record<string, number>;
    windows?: boolean;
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

    let step: Step = c.steps[0];
    let ps: Ps = [];
    let procAsks = 0;
    const procsOf = (rows: Ps) => {
        const procs = new Map<number, ProcessInfo>();
        for (const [pid, ppid, start, command, argv] of rows) procs.set(pid, argv ? { ppid, start, command, argv } : { ppid, start, command });
        return procs;
    };
    let screens: Record<string, string> = {};
    let reads: string[] = [];
    let labels: unknown[] = [];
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
    const codex = {
        find: () => (step.codex ?? []).map(([paneId, sessionId]) => ({ paneId, sessionId })),
    };
    const now = vi.spyOn(Date, 'now').mockImplementation(() => step.now);
    const kill = vi.spyOn(process, 'kill').mockImplementation(((pid: number) => {
        if (step.dead?.includes(pid)) throw Object.assign(new Error('ESRCH'), { code: 'ESRCH' });
        return true;
    }) as never);
    vi.stubEnv('CLAUDE_CONFIG_DIR', '');
    // Made once the clock is the case's: Alma began watching at the first step.
    const src = new HerdrCoreSource(client as never, {
        home: dir,
        claudeConfigDirs: () => [],
        processes: () => {
            procAsks++;
            return Promise.resolve(procsOf(ps));
        },
        platform: c.windows ? 'win32' : 'linux',
        codex: codex as never,
    });
    const s = src as any;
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
            procAsks = 0;
            for (const rel of step.remove ?? []) fs.rmSync(path.join(dir, rel), { force: true });
            write(dir, step.files, step.mtimes);
            const terminals = step.terminals;
            s.noticeTitles(terminals);
            s.dropLeftStatus(terminals);
            s.findSessions(terminals);
            s.inferStatus(terminals);
            const each = terminals.map(t => ({ address: t.address, status: t.status ?? null, status_ms: t.status_ms ?? null }));
            await new Promise(r => setImmediate(r));
            out.push({
                reads,
                labels,
                procAsks,
                terminals: each,
                turns: sorted(
                    s.turns as Map<string, { file: string; mtime: number; size: number; written: number; turn: unknown; state: string | null; since: number }>,
                    v => [v.file, v.mtime, v.size, v.written, v.turn, v.state, v.since]
                ),
                transcripts: sorted(s.transcripts as Map<string, { file: string; at: number }>, v => [v.file, v.at]),
                asking: sorted(s.asking as Map<string, boolean>, v => v),
                readAt: sorted(s.screenReadAt as Map<string, number>, v => v),
                askedAt: sorted(s.screenAskedAt as Map<string, number>, v => v),
                titles: sorted(s.titles as Map<string, unknown>, v => v),
            });
        }
    } finally {
        now.mockRestore();
        kill.mockRestore();
        vi.unstubAllEnvs();
    }
    return out;
}

describe('core-source statuses golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'corestatus-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'corestatus-')));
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
