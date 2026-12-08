/**
 * The differential golden for the Go port of HerdrCoreSource's Claude
 * session rules (server-go/internal/herdr/coreclaude.go): every case in
 * testdata/coreclaude-cases.json run through HerdrCoreSource itself, step
 * by step, with a fake hc, process list, clock and process.kill.
 * `HERDR_GOLDEN_UPDATE=1` writes coreclaude-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestCoreClaudeGolden) compares its
 * own output to the same file, byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it, vi } from 'vitest';
import type { CoreTerminal } from './core-snapshot';
import { HerdrCoreSource, type ProcessInfo } from './core-source';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'coreclaude-golden.jsonl');

type Ps = [number, number, number, string, string[]?][];

interface Step {
    now: number;
    ps?: Ps;
    dead?: number[];
    screens?: Record<string, string>;
    files?: Record<string, string>;
    mtimes?: Record<string, number>;
    remove?: string[];
    terminals: CoreTerminal[];
}

interface Case {
    name: string;
    files?: Record<string, string>;
    mkdirs?: string[];
    links?: Record<string, string>;
    mtimes?: Record<string, number>;
    extraDirs?: string[];
    windows?: boolean;
    steps: Step[];
    labelChecks?: [Record<string, string> | null, string][];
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

function sorted<V>(m: Map<string, V>, f: (v: V) => unknown): Record<string, unknown> {
    return Object.fromEntries([...m.keys()].sort().map(k => [k, f(m.get(k)!)]));
}

async function run(c: Case, dir: string): Promise<unknown> {
    for (const d of c.mkdirs ?? []) fs.mkdirSync(path.join(dir, d), { recursive: true });
    write(dir, c.files, c.mtimes);
    for (const [rel, to] of Object.entries(c.links ?? {})) fs.symlinkSync(to, path.join(dir, rel));

    let step: Step = c.steps[0];
    let ps: Ps = [];
    let screens: Record<string, string> = {};
    let asked = 0;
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
    const extra = (c.extraDirs ?? []).map(d => (d ? path.join(dir, d) : ''));
    const src = new HerdrCoreSource(client as never, {
        home: dir,
        claudeConfigDirs: () => extra,
        processes: () => {
            asked++;
            const m = new Map<number, ProcessInfo>();
            for (const [pid, ppid, start, command, argv] of ps) m.set(pid, argv ? { ppid, start, command, argv } : { ppid, start, command });
            return Promise.resolve(m);
        },
        platform: c.windows ? 'win32' : 'linux',
    });
    const s = src as any;
    const now = vi.spyOn(Date, 'now').mockImplementation(() => step.now);
    const kill = vi.spyOn(process, 'kill').mockImplementation(((pid: number) => {
        if (step.dead?.includes(pid)) throw Object.assign(new Error('ESRCH'), { code: 'ESRCH' });
        return true;
    }) as never);
    const out: unknown[] = [];
    try {
        for (const raw of c.steps) {
            step = raw;
            if (step.ps) ps = step.ps;
            screens = { ...screens, ...(step.screens ?? {}) };
            asked = 0;
            reads = [];
            labels = [];
            for (const rel of step.remove ?? []) fs.rmSync(path.join(dir, rel), { force: true });
            write(dir, step.files, step.mtimes);
            const terminals = step.terminals;
            s.findClaudeSessions(terminals);
            s.followWritten(terminals);
            const each = terminals.map(t => {
                const agent: string | null = s.agentOf(t);
                const file = s.claudeSession(t.foreground?.pid ?? t.pid ?? 0);
                const session = agent === 'pi' || agent === 'agy' ? 'skip' : src.sessionOf(t, agent);
                return {
                    address: t.address,
                    agent,
                    session,
                    file: file && {
                        id: file.id,
                        cwd: file.cwd ?? null,
                        parkedJobId: file.parkedJobId ?? null,
                        dir: file.dir,
                        status: file.status ?? null,
                        statusAt: file.statusAt ?? null,
                    },
                    labels: t.labels ?? null,
                };
            });
            const addresses = new Set(terminals.map(t => t.address));
            for (const a of s.claudeTitles.keys()) if (!addresses.has(a)) s.claudeTitles.delete(a);
            await new Promise(r => setImmediate(r));
            out.push({
                asked,
                reads,
                labels,
                terminals: each,
                found: sorted(s.claudeFound as Map<string, string>, v => v),
                written: sorted(s.claudeWritten as Map<string, { from: string; id: string }>, v => [v.from, v.id]),
                lastFound: sorted(s.lastFound as Map<string, { fg: number; id: string }>, v => [v.fg, v.id]),
                titles: sorted(s.claudeTitles as Map<string, { at: number; title: string | null }>, v => [v.at, v.title]),
            });
        }
    } finally {
        now.mockRestore();
        kill.mockRestore();
    }
    const checks = (c.labelChecks ?? []).map(([l, agent]) =>
        src.sessionOf({ address: 'x', ...(l ? { labels: l } : {}) } as CoreTerminal, agent)
    );
    return { steps: out, checks };
}

describe('core-source Claude sessions golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'coreclaude-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'coreclaude-')));
    const was = process.env.CLAUDE_CONFIG_DIR;
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, async () => {
            if (i === 0) delete process.env.CLAUDE_CONFIG_DIR;
            const dir = path.join(root, 'c' + i);
            fs.mkdirSync(dir);
            const out = await run(fill(c, dir), dir);
            const esc = JSON.stringify(dir).slice(1, -1);
            lines[i] = JSON.stringify({ name: c.name, out }).split(esc).join('@DIR@');
        });
    });
    afterAll(() => {
        if (was !== undefined) process.env.CLAUDE_CONFIG_DIR = was;
        fs.rmSync(root, { recursive: true, force: true });
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
