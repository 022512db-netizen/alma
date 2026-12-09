/**
 * The differential golden for the Go port of HerdrCoreSource's call()
 * (server-go/internal/herdr/corecall.go): every case in
 * testdata/corecall-cases.json run through HerdrCoreSource.call step by
 * step, against a fake hc that keeps its terminals, machines and Herdr.app's
 * layout doc, with a fixed clock and fixed ids. `HERDR_GOLDEN_UPDATE=1`
 * writes corecall-golden.jsonl; otherwise the output must equal it. The Go
 * test (TestCoreCallGolden) compares its own output to the same file, byte
 * for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it, vi } from 'vitest';
import { HerdrRpcError } from './client';
import { HerdrCoreSource } from './core-source';

// New workspaces and tabs get ids from 16 random bytes: here 01…, 02….
const ids = vi.hoisted(() => ({ n: 0 }));
vi.mock('crypto', async importOriginal => {
    const real = await importOriginal<typeof import('crypto')>();
    const randomBytes = (size: number) => Buffer.alloc(size, ++ids.n % 256);
    return { ...real, default: { ...real, randomBytes }, randomBytes };
});

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'corecall-golden.jsonl');

type Json = any;

interface Step {
    call: [string, Record<string, unknown>];
    now?: number;
    app?: boolean;
    machines?: Json[] | 'throw';
    addMachine?: boolean;
    failRun?: string[];
    conflicts?: number;
    docFail?: [string, string];
    docError?: [string, string];
    listError?: string;
    listErrorCode?: [string, string];
}

interface Case {
    name: string;
    windows?: boolean;
    app?: boolean;
    layout: { value: Json; version: number } | null;
    terminals: Json[];
    machines?: Json[];
    addMachine?: boolean;
    getErrors?: Record<string, [string, string]>;
    steps: Step[];
}

const clone = <T>(v: T): T => (v === undefined ? v : JSON.parse(JSON.stringify(v)));

/** Until every answer under way has landed (each may ask for another). */
async function settle(): Promise<void> {
    for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r));
}

async function run(c: Case, home: string): Promise<unknown> {
    ids.n = 0;
    let step: Step = c.steps[0];
    const st = {
        app: c.app ?? false,
        machines: clone(c.machines ?? []) as Json[] | 'throw',
        addMachine: c.addMachine ?? false,
        terminals: clone(c.terminals) as Json[],
        doc: clone(c.layout ?? { value: null, version: 0 }) as { value: Json; version: number },
        made: 100,
        conflicts: 0,
    };
    let calls: unknown[] = [];
    let closed: unknown[] = [];
    const fail = (e: [string, string]) => Promise.reject(new HerdrRpcError(e[0], e[1]));
    const client = {
        call: (method: string, p: Json, ms: number) => {
            switch (method) {
                case 'hello':
                    calls.push(['hello', ms]);
                    return Promise.resolve({ features: ['ansi'] });
                case 'terminal.get': {
                    calls.push(['get', ms, p.terminal]);
                    const e = c.getErrors?.[p.terminal];
                    if (e) return fail(e);
                    const t = st.terminals.find(x => x.address === p.terminal);
                    return t ? Promise.resolve(clone(t)) : fail(['not_found', `no terminal ${p.terminal}`]);
                }
                case 'terminal.list':
                    calls.push(['list', ms]);
                    if (step.listError) return Promise.reject(new Error(step.listError));
                    if (step.listErrorCode) return fail(step.listErrorCode);
                    return Promise.resolve({ terminals: clone(st.terminals) });
                case 'doc.get':
                    calls.push(['doc.get', ms, p.name]);
                    if (step.docError) return fail(step.docError);
                    return Promise.resolve(clone(st.doc));
                case 'doc.set':
                    calls.push(['doc.set', ms, p.name, p.version ?? null]);
                    if (st.conflicts > 0) {
                        st.conflicts--;
                        return fail(['conflict', 'stale version']);
                    }
                    if (step.docFail) return fail(step.docFail);
                    st.doc = { value: clone(p.value), version: st.doc.version + 1 };
                    return Promise.resolve({ version: st.doc.version });
                case 'machine.list':
                    calls.push(['machines', ms]);
                    return st.machines === 'throw' ? Promise.reject(new Error('no machines')) : Promise.resolve({ machines: clone(st.machines) });
                case 'machine.add':
                    calls.push(['add', ms, p.name, p.via]);
                    if (!st.addMachine || st.machines === 'throw') return fail(['method_not_found', 'no machine.add']);
                    st.machines.push({ name: p.name, target: p.via });
                    return Promise.resolve({ name: p.name });
                case 'terminal.run': {
                    calls.push(['run', ms, p.cwd, p.on ?? null, p.labels, p.keep, p.argv]);
                    if (step.failRun?.includes(p.on ?? 'local')) return fail(['spawn_failed', 'cannot start the shell']);
                    const address = (p.on ? `${p.on}/` : '') + `t${st.made++}`;
                    const t = { address, state: 'live', cwd: p.cwd, labels: p.labels };
                    st.terminals.push(t);
                    return Promise.resolve(clone(t));
                }
                case 'terminal.kill': {
                    closed.push(['kill', ms, p.terminal]);
                    const t = st.terminals.find(x => x.address === p.terminal);
                    if (!t) return fail(['not_found', `no terminal ${p.terminal}`]);
                    t.state = 'exited';
                    return Promise.resolve({});
                }
                case 'terminal.rm':
                    closed.push(['rm', ms, p.terminal]);
                    st.terminals = st.terminals.filter(x => x.address !== p.terminal);
                    return Promise.resolve({});
                case 'terminal.read':
                    calls.push(['read', ms, p.terminal]);
                    return Promise.resolve({ text: '' });
                case 'terminal.label':
                    calls.push(['label', ms, p.terminal, p.labels]);
                    return Promise.resolve({});
            }
            calls.push(['unexpected', method]);
            return Promise.reject(new Error('unexpected ' + method));
        },
    };
    const now = vi.spyOn(Date, 'now').mockImplementation(() => step.now ?? 1_000_000_000_000);
    const src = new HerdrCoreSource(client as never, {
        home,
        appSocket: path.join(home, 'app', 'herdr-app.sock'),
        claudeConfigDirs: () => [],
        processes: () => Promise.resolve(new Map()),
        platform: c.windows ? 'win32' : 'linux',
        codex: { find: () => [] } as never,
        machineExec: async () => ({ code: 1, stdout: Buffer.from('') }),
        mirrorDir: path.join(home, 'mirror'),
    });
    (src as any).appRunning = async () => st.app;
    const out: unknown[] = [];
    try {
        for (const raw of c.steps) {
            step = raw;
            if (step.app !== undefined) st.app = step.app;
            if (step.machines !== undefined) st.machines = clone(step.machines);
            if (step.addMachine !== undefined) st.addMachine = step.addMachine;
            st.conflicts = step.conflicts ?? 0;
            calls = [];
            closed = [];
            let r: unknown;
            try {
                r = await src.call(step.call[0], clone(step.call[1]), 7_000);
            } catch (e) {
                r = { error: e instanceof HerdrRpcError ? { code: e.code, message: e.message } : { message: (e as Error).message } };
            }
            await settle();
            out.push({
                r: r ?? null,
                calls: [...calls],
                closed: closed.map(x => JSON.stringify(x)).sort(),
                doc: clone(st.doc),
                terminals: st.terminals.map(t => [t.address, t.state ?? null]),
            });
        }
    } finally {
        now.mockRestore();
    }
    return out;
}

describe('core-source call golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'corecall-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'corecall-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, async () => {
            vi.stubEnv('CLAUDE_CONFIG_DIR', '');
            vi.stubEnv('CODEX_HOME', '');
            try {
                const dir = path.join(root, 'c' + i);
                fs.mkdirSync(dir);
                const out = await run(c, dir);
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
