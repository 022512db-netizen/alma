/**
 * The differential golden for the readers behind the snapshot's pane
 * extras (index.ts asksPerson, piAsksOnScreen, agyBoxOnScreen,
 * piRunsByTranscript, agyTurnOf; turn-title.ts PaneTurnTitles;
 * server-go/internal/herdr/panereaders.go): every case in
 * testdata/panereaders-cases.json run step by step against a service whose
 * transcripts are files in a sandbox HOME, whose screens herdr's pane.read
 * answers as the case's `read` says, with remoteAddress and the running
 * Claude Codes' config folders answered from the case's `env`, a mocked
 * clock and fake timers. `HERDR_GOLDEN_UPDATE=1` writes
 * panereaders-golden.jsonl; otherwise the output must equal it. The Go
 * test (TestPaneReadersGolden) compares its own output to the same file,
 * byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { HerdrService } from './index';
import { PaneTurnTitles } from './turn-title';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'panereaders-golden.jsonl');

type Json = any;

const ENV_KEYS = [
    'HOME',
    'SHELL',
    'CLAUDE_CONFIG_DIR',
    'ANTIGRAVITY_GEMINI_DIR',
    'ANTIGRAVITY_APP_DATA_DIR',
    'JETSKI_APP_DATA_DIR',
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
    for (let i = 0; i < 5; i++) await new Promise(r => setImmediate(r));
};

/** v with every "@DIR@" in its strings as dir. */
function withDir(v: Json, dir: string): Json {
    return JSON.parse(JSON.stringify(v ?? null).split('@DIR@').join(dir.replace(/\\/g, '\\\\')));
}

async function runCase(c: Json, dir: string): Promise<unknown> {
    let clock = 1_000_000_000_000;
    const now = vi.spyOn(Date, 'now').mockImplementation(() => clock);
    process.env.HOME = path.join(dir, 'home');
    process.env.ALMA_WORKTREES_DIR = path.join(dir, 'worktrees');
    process.env.ALMA_HERDR_SHARED_DIR = path.join(dir, 'shared');
    if (c.claudeEnv) process.env.CLAUDE_CONFIG_DIR = path.join(dir, c.claudeEnv);
    fs.mkdirSync(process.env.HOME, { recursive: true });
    const dataDir = path.join(dir, 'data');
    fs.mkdirSync(dataDir, { recursive: true });
    const svc = new HerdrService({ dataDir });
    const s = svc as unknown as Record<string, any>;
    s.hub.stop();
    let calls: unknown[] = [];
    let redecorates = 0;
    const env: Json = { ...(c.env ?? {}) };
    const rec = (r: unknown[]) => void calls.push(r);
    const ask = answerer(c.read);
    s.call = async (method: string, params: { pane_id: string }, timeoutMs: number) => {
        rec([method, params, timeoutMs]);
        return ask(params.pane_id);
    };
    s.hub.redecorate = () => void redecorates++;
    s.remoteAddress = (id: string) => {
        rec(['remote', id]);
        return env.remote?.[id] ?? null;
    };
    s.claudeConfigDirsNow = () => {
        rec(['claudeDirs']);
        return ((env.claudeDirs ?? []) as string[]).map(d => path.join(dir, d));
    };
    const titles = new PaneTurnTitles();
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });

    const write = (files: Record<string, string[]>, ago: number) => {
        for (const [rel, lines] of Object.entries(files)) {
            const file = path.join(dir, rel);
            fs.mkdirSync(path.dirname(file), { recursive: true });
            fs.writeFileSync(file, lines.map(l => l + '\n').join(''));
            const t = (clock - ago) / 1000;
            fs.utimesSync(file, t, t);
        }
    };
    if (c.files) write(c.files, c.ago ?? 0);

    const steps: unknown[] = [];
    try {
        for (const st of (c.steps ?? []) as Json[]) {
            if (typeof st.now === 'number') {
                clock = st.now;
                continue;
            }
            if (st.set) {
                Object.assign(env, st.set);
                continue;
            }
            if (st.write) {
                write(st.write, st.ago ?? 0);
                continue;
            }
            if (st.rm) {
                for (const rel of st.rm as string[]) fs.rmSync(path.join(dir, rel), { force: true });
                continue;
            }
            calls = [];
            const step: Json = {};
            if (typeof st.advance === 'number') {
                vi.advanceTimersByTime(st.advance);
                await flush();
            } else if (st.asks) {
                step.out = s.asksPerson(withDir(st.asks, dir));
                await flush();
            } else if (st.piAsks) {
                step.out = s.piAsksOnScreen(st.piAsks[0], withDir(st.piAsks[1], dir));
                await flush();
            } else if (st.agyBox) {
                step.out = s.agyBoxOnScreen(st.agyBox[0], withDir(st.agyBox[1], dir));
                await flush();
            } else if (st.piRuns) {
                step.out = s.piRunsByTranscript(st.piRuns[0], withDir(st.piRuns[1], dir));
                await flush();
            } else if (st.agyTurn) {
                step.out = s.agyTurnOf(st.agyTurn[0], withDir(st.agyTurn[1], dir), st.agyTurn[2] ?? undefined);
                await flush();
            } else if (st.seen) {
                step.out = titles.seen(st.seen);
            } else if (st.has !== undefined) {
                step.out = titles.has(st.has);
            } else if (st.title) {
                step.out = titles.set(st.title[0], st.title[1], st.title[2]);
            } else if (st.get) {
                step.out = titles.get(st.get[0], st.get[1]) ?? null;
            } else {
                throw new Error(`unknown step ${JSON.stringify(st)}`);
            }
            step.calls = calls;
            step.redecorates = redecorates;
            steps.push(JSON.parse(JSON.stringify(step)));
        }
    } finally {
        vi.clearAllTimers();
        vi.useRealTimers();
        now.mockRestore();
        delete process.env.CLAUDE_CONFIG_DIR;
    }
    return { steps };
}

describe('pane readers golden', () => {
    it('matches panereaders-golden.jsonl', async () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'panereaders-cases.json'), 'utf8')).cases as Json[];
        const root = fs.realpathSync(fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), 'panereaders-')));
        const lines: string[] = [];
        try {
            for (let i = 0; i < cases.length; i++) {
                const dir = path.join(root, 'c' + i);
                fs.mkdirSync(dir);
                const out = await runCase(cases[i], dir);
                const esc = JSON.stringify(dir).slice(1, -1);
                lines.push(JSON.stringify({ name: cases[i].name, out }).split(esc).join('@DIR@'));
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
