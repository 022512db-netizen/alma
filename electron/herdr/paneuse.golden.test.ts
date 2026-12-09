/**
 * The differential golden for the service's record of panes in use and what
 * the hub listener does with each snapshot about it (index.ts used, typed,
 * viewingTerminal, atTerminal, viewing, noteUse with pruneSleep and
 * forgetSessions; server-go/internal/herdr/paneuse.go): every case in
 * testdata/paneuse-cases.json run against a real HerdrService, its own
 * archive and sleep store in a temp folder, a mocked clock.
 * `HERDR_GOLDEN_UPDATE=1` writes paneuse-golden.jsonl; otherwise the output
 * must equal it. The Go test (TestPaneUseGolden) compares its own output to
 * the same file, byte for byte.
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
const GOLDEN = path.join(TESTDATA, 'paneuse-golden.jsonl');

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

const entries = (m: Map<string, unknown>) => [...m.entries()].sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));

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
    let changed = 0;
    s.archiveChanged = () => void changed++;
    const closers = new Map<string, () => void>();

    const steps: unknown[] = [];
    try {
        for (const st of (c.steps ?? []) as Json[]) {
            if (typeof st.now === 'number') {
                clock = st.now;
                continue;
            }
            const out: Record<string, unknown> = {};
            if ('used' in st) svc.used(st.used);
            else if ('typed' in st) svc.typed(st.typed);
            else if (st.view) closers.set(st.key, svc.viewing(st.view));
            else if (st.termView) closers.set(st.key, svc.viewingTerminal(st.termView));
            else if (st.close) closers.get(st.close)?.();
            else if (st.closing) {
                if (st.on) s.closing.add(st.closing);
                else s.closing.delete(st.closing);
            } else if (st.archive) s.archive.add(st.archive);
            else if (st.sleep) {
                s.sleep.add({
                    pane_id: st.sleep,
                    tab_id: 't',
                    workspace_id: 'w',
                    agent: 'claude',
                    agent_session: { agent: 'claude', value: 'x' },
                    args: [],
                    cwd: null,
                    terminal_title: null,
                    slept_at: 1,
                    asleep: true,
                });
            } else if (st.written) s.writtenAt.set(st.written, { at: 1, checked: clock, key: '' });
            else if (st.at) out.at = (st.at as string[]).map(id => [id, svc.atTerminal(id), s.viewers.has(id)]);
            else if ('snap' in st) s.noteUse(st.snap);
            else throw new Error(`unknown step ${JSON.stringify(st)}`);
            steps.push({
                ...out,
                lastUsed: entries(s.lastUsed),
                typedAt: entries(s.typedAt),
                written: [...s.writtenAt.keys()].sort(),
                sleepMissing: entries(s.sleepMissing),
                asleep: s.sleep.list().map((p: Json) => p.pane_id).sort(),
                archived: s.archive.list().map((a: Json) => a.id),
                changed,
            });
        }
    } finally {
        for (const close of closers.values()) close();
        now.mockRestore();
    }
    return { steps };
}

describe('pane use golden', () => {
    it('matches paneuse-golden.jsonl', async () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'paneuse-cases.json'), 'utf8')).cases as Json[];
        const root = fs.realpathSync(fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), 'paneuse-')));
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
