/**
 * The differential golden for the Go port of HerdrCoreSource's snapshot
 * (server-go/internal/herdr/coresource.go): every case in
 * testdata/coresource-cases.json run through HerdrCoreSource.snapshot step
 * by step, with a fake hc, Codex finder, other machine, process list,
 * clock, process.kill and `ps`/PowerShell. `HERDR_GOLDEN_UPDATE=1` writes
 * coresource-golden.jsonl; otherwise the output must equal it. The Go test
 * (TestCoreSourceGolden) compares its own output to the same file, byte
 * for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it, vi } from 'vitest';
import type { CoreTerminal } from './core-snapshot';
import { HerdrCoreSource, type ProcessInfo } from './core-source';

// No `ps` or PowerShell is ever run: a pi start asked for is not known.
vi.mock('child_process', async importOriginal => {
    const real = await importOriginal<typeof import('child_process')>();
    const execFile = (_cmd: string, _args: string[], _opts: unknown, cb: (err: Error | null, out: string) => void) => {
        setImmediate(() => cb(new Error('no ps here'), ''));
        return {} as never;
    };
    return { ...real, default: { ...real, execFile }, execFile };
});

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'coresource-golden.jsonl');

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
    /** Herdr.app's layout doc; "throw": doc.get fails. */
    layout?: unknown;
    /** hello's features; "throw": hello fails. */
    hello?: string[] | 'throw';
    listError?: string;
    terminals: CoreTerminal[];
    unreadable?: string[];
    transcripts?: [string, string, string][];
    explain?: string[];
    features?: string[];
    under?: boolean;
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

/** Until every answer under way has landed (each may ask for another). */
async function settle(): Promise<void> {
    for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r));
}

async function run(c: Case, dir: string): Promise<unknown> {
    write(dir, c.files, c.mtimes);
    let step: Step = c.steps[0];
    let ps: Ps = [];
    const procsOf = (rows: Ps) => {
        const procs = new Map<number, ProcessInfo>();
        for (const [pid, ppid, start, command, argv] of rows) procs.set(pid, argv ? { ppid, start, command, argv } : { ppid, start, command });
        return procs;
    };
    let screens: Record<string, string> = {};
    let calls: unknown[] = [];
    let procAsks = 0;
    const client = {
        call: (method: string, params: { terminal?: string; labels?: Record<string, string>; name?: string }) => {
            if (method === 'terminal.list') {
                return step.listError ? Promise.reject(new Error(step.listError)) : Promise.resolve({ terminals: step.terminals });
            }
            if (method === 'doc.get') {
                calls.push(['doc.get', params.name]);
                return step.layout === 'throw' ? Promise.reject(new Error('no doc')) : Promise.resolve(step.layout ?? null);
            }
            if (method === 'terminal.read') {
                calls.push(['read', params.terminal]);
                return Promise.resolve({ text: screens[params.terminal!] ?? '' });
            }
            if (method === 'terminal.label') {
                calls.push(['label', params.terminal, params.labels]);
                return Promise.resolve({});
            }
            if (method === 'hello') {
                calls.push(['hello']);
                return step.hello === 'throw' ? Promise.reject(new Error('old hc')) : Promise.resolve({ features: step.hello ?? [] });
            }
            calls.push(['unexpected', method]);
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
    const src = new HerdrCoreSource(client as never, {
        home: dir,
        appSocket: path.join(dir, 'app', 'herdr-app.sock'),
        claudeConfigDirs: () => [],
        processes: () => {
            procAsks++;
            return Promise.resolve(procsOf(ps));
        },
        platform: c.windows ? 'win32' : 'linux',
        codex: codex as never,
        // hc can't run a program on another machine (one on Windows, say).
        machineExec: async (machine: string, _line: string, timeoutS: number) => {
            calls.push(['exec', machine, timeoutS]);
            return { code: 1, stdout: Buffer.from('') };
        },
        mirrorDir: path.join(dir, 'mirror'),
    });
    const s = src as any;
    const out: unknown[] = [];
    try {
        for (const raw of c.steps) {
            step = raw;
            if (step.ps) ps = step.ps;
            screens = { ...screens, ...(step.screens ?? {}) };
            calls = [];
            procAsks = 0;
            for (const rel of step.remove ?? []) fs.rmSync(path.join(dir, rel), { force: true });
            write(dir, step.files, step.mtimes);
            let snap: unknown;
            try {
                snap = await src.snapshot();
            } catch (e) {
                snap = { error: (e as Error).message };
            }
            await settle();
            const o: Record<string, unknown> = { snap, calls: [...calls], procAsks };
            if (step.unreadable) o.unreadable = Object.fromEntries(step.unreadable.map(a => [a, src.machineUnreadable(a)]));
            if (step.transcripts) {
                const got: unknown[] = [];
                for (const [a, agent, id] of step.transcripts) got.push(await src.remoteTranscript(a, agent, id));
                o.transcripts = got;
            }
            if (step.explain) o.explain = Object.fromEntries(step.explain.map(a => [a, src.explainCodex(a)]));
            if (step.features) {
                const got: Record<string, boolean> = {};
                for (const f of step.features) got[f] = await s.hasFeature(f, 1_000);
                o.features = got;
                o.featureCalls = calls.filter(x => (x as string[])[0] === 'hello').length;
            }
            if (step.under) o.under = s.codexUnderShells();
            out.push(o);
        }
    } finally {
        now.mockRestore();
        kill.mockRestore();
    }
    return out;
}

describe('core-source snapshot golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'coresource-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'coresource-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, async () => {
            vi.stubEnv('CLAUDE_CONFIG_DIR', '');
            vi.stubEnv('CODEX_HOME', '');
            try {
                const dir = path.join(root, 'c' + i);
                fs.mkdirSync(dir);
                const out = await run(fill(c, dir), dir);
                const esc = JSON.stringify(dir).slice(1, -1);
                lines[i] = JSON.stringify({ name: c.name, out }).split(esc).join('@DIR@');
            } finally {
                vi.unstubAllEnvs();
            }
        });
    });
    afterAll(() => {
        fs.rmSync(root, { recursive: true, force: true });
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
