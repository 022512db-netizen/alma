/**
 * The differential golden for G69's Go port of agy-session.ts
 * (server-go/internal/herdrtranscript/agysession.go): every case in
 * testdata/agysession-cases.json is a run of steps (files, databases
 * written with SQL, the parsers, looks with pgrep/lsof/ps answered from the
 * case, agy's index, the folder guess), run through the TypeScript, one
 * JSON line each. `HERDR_GOLDEN_UPDATE=1` writes agysession-golden.jsonl;
 * otherwise the output must equal it. The Go test (TestAgySessionGolden)
 * compares its own output to the same file. Each case gets a fresh module,
 * so what it keeps between calls (seen app data folders, logs read, the
 * lock scan) starts empty.
 */
import Database from 'better-sqlite3';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { fileURLToPath } from 'url';
import { afterAll, describe, expect, it, vi } from 'vitest';

const shell = vi.hoisted(() => ({ calls: [] as string[], answers: [] as [string, string][] }));

vi.mock('child_process', async importOriginal => {
    const actual = await importOriginal<typeof import('child_process')>();
    const util = await import('util');
    const execFile = Object.assign(
        () => {
            throw new Error('execFile without promisify');
        },
        {
            [util.promisify.custom]: async (cmd: string, args: string[]) => {
                const line = [cmd, ...args].join(' ');
                shell.calls.push(line);
                const hit = shell.answers.find(([c]) => c === line);
                return { stdout: hit ? hit[1] : '', stderr: '' };
            },
        }
    );
    return { ...actual, default: { ...actual, execFile }, execFile };
});

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdrtranscript', 'testdata');
const GOLDEN = path.join(TESTDATA, 'agysession-golden.jsonl');

type Case = { name: string; steps: Record<string, any>[] };
type Mod = typeof import('./agy-session');

/** Every "@DIR@" in a case's strings as the case's folder. */
function fill(v: any, dir: string): any {
    if (typeof v === 'string') return v.split('@DIR@').join(dir);
    if (Array.isArray(v)) return v.map(x => fill(x, dir));
    if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x, dir)]));
    return v;
}

const num = (n: number) => (Number.isNaN(n) ? 'NaN' : n);
const look = (l: { conversations: Map<string, string>; panes: Set<string> }) => ({ conversations: [...l.conversations], panes: [...l.panes] });
// A Map: a pane named twice keeps its first place and its last processes.
const procs = (list: [string, { pid: number; start: number }[]][]) => new Map(list);

async function run(m: Mod, c: Case, dir: string): Promise<unknown[]> {
    const out: unknown[] = [];
    for (const step of c.steps) {
        const [kind, v] = Object.entries(step)[0];
        switch (kind) {
            case 'write': {
                const p = path.join(dir, v.path);
                fs.mkdirSync(path.dirname(p), { recursive: true });
                fs.writeFileSync(p, v.text);
                if (v.mtime !== undefined) fs.utimesSync(p, new Date(v.mtime), new Date(v.mtime));
                break;
            }
            case 'append':
                fs.appendFileSync(path.join(dir, v.path), v.text.repeat(v.repeat ?? 1));
                break;
            case 'touch':
                fs.utimesSync(path.join(dir, v.path), new Date(v.mtime), new Date(v.mtime));
                break;
            case 'mkdir':
                fs.mkdirSync(path.join(dir, v), { recursive: true });
                break;
            case 'rm':
                fs.rmSync(path.join(dir, v), { recursive: true, force: true });
                break;
            case 'symlink': {
                const p = path.join(dir, v.path);
                fs.mkdirSync(path.dirname(p), { recursive: true });
                fs.symlinkSync(v.target, p);
                break;
            }
            case 'sql': {
                const p = path.join(dir, v.db);
                fs.mkdirSync(path.dirname(p), { recursive: true });
                const conn = new Database(p);
                conn.exec(v.exec);
                conn.close();
                break;
            }
            case 'presence':
                out.push(m.presenceConversation(v));
                break;
            case 'paneOf':
                out.push(m.agyPaneOf(v));
                break;
            case 'ps':
                out.push([...m.parseAgyPs(v)]);
                break;
            case 'lsof': {
                const at = v.at as Record<string, number> | undefined;
                out.push([...(at ? m.parseLsofPresence(v.text, f => at[f] ?? 0) : m.parseLsofPresence(v.text))]);
                break;
            }
            case 'dirs':
                out.push(m.agyDataDirs(v.home, v.env));
                break;
            case 'logPid':
                out.push(m.agyLogPid(v));
                break;
            case 'logConv':
                out.push(m.agyLogConversation(v));
                break;
            case 'logs':
                out.push(look(m.agyLookFromLogs(procs(v.panes), v.roots)));
                break;
            case 'logSettings':
                out.push(m.agyLogSettings(v));
                break;
            case 'live':
                out.push(m.agyLiveSettings(path.join(dir, v)));
                break;
            case 'conv': {
                const platform = Object.getOwnPropertyDescriptor(process, 'platform')!;
                Object.defineProperty(process, 'platform', { value: v.platform, configurable: true });
                const now = vi.spyOn(Date, 'now').mockReturnValue(v.now);
                vi.stubEnv('HOME', path.join(dir, 'home'));
                for (const k of ['ANTIGRAVITY_GEMINI_DIR', 'ANTIGRAVITY_APP_DATA_DIR', 'JETSKI_APP_DATA_DIR']) vi.stubEnv(k, v.env?.[k] ?? '');
                shell.calls = [];
                shell.answers = v.run ?? [];
                try {
                    const l = await m.agyConversations(v.panes ? () => procs(v.panes) : undefined);
                    out.push({ ...look(l), calls: shell.calls });
                } finally {
                    vi.unstubAllEnvs();
                    now.mockRestore();
                    Object.defineProperty(process, 'platform', platform);
                }
                break;
            }
            case 'transcript':
                out.push(m.findAgyTranscript(v.id, os.homedir(), v.roots));
                break;
            case 'time':
                out.push((v as string[]).map(t => num(m.agyTime(t))));
                break;
            case 'url':
                out.push(
                    (v.list as string[]).map(u => {
                        try {
                            return fileURLToPath(u, { windows: !!v.win });
                        } catch {
                            return 'THROW';
                        }
                    })
                );
                break;
            case 'recent':
                out.push(m.agyRecentConversations(v).map(r => ({ id: r.id, workspaces: r.workspaces, at: num(r.at) })));
                break;
            case 'index':
                out.push(m.agyIndexEntry(v));
                break;
            case 'guess': {
                const claimed = (v.claimed ?? {}) as Record<string, string[]>;
                out.push([...m.guessAgyConversations(v.panes, v.recent, p => new Set(claimed[p] ?? []))]);
                break;
            }
            default:
                throw new Error('unknown step ' + kind);
        }
    }
    return out;
}

describe('agy-session golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'agysession-cases.json'), 'utf8')) as { cases: Case[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'agysession-')));
    const lines: string[] = [];
    cases.forEach((c, i) => {
        it(c.name, async () => {
            const dir = path.join(root, 'c' + i);
            fs.mkdirSync(dir);
            vi.resetModules();
            const m = await import('./agy-session');
            const out = await run(m, fill(c, dir), dir);
            const esc = (s: string) => JSON.stringify(s).slice(1, -1);
            lines[i] = JSON.stringify({ name: c.name, out }).split(esc(dir)).join('@DIR@');
        });
    });
    afterAll(() => {
        fs.rmSync(root, { recursive: true, force: true });
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
