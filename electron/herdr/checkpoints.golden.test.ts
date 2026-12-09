/**
 * The differential golden for worktree checkpoints (checkpoints.ts;
 * server-go/internal/herdr/checkpoints.go): every case in
 * testdata/checkpoints-cases.json either picks a checkpoint (checkpointFor)
 * or runs a scenario against a real git repository in a temp folder, with
 * HOME and git's global and system config sandboxed and a fake clock:
 * files written and removed, snapshots, lists, changes and restores, the
 * worktree's files and `git status` after. Trees are content hashes, so
 * both sides name them alike. `HERDR_GOLDEN_UPDATE=1` writes
 * checkpoints-golden.jsonl; otherwise the output must equal it. The Go test
 * (TestCheckpointsGolden) compares its own output to the same file.
 */
import { execFileSync } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { checkpointFor, HerdrCheckpoints, type Checkpoint } from './checkpoints';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'checkpoints-golden.jsonl');

const SANDBOX_KEYS = ['HOME', 'GIT_CONFIG_NOSYSTEM', 'GIT_CONFIG_GLOBAL', 'GIT_AUTHOR_NAME', 'GIT_AUTHOR_EMAIL', 'GIT_COMMITTER_NAME', 'GIT_COMMITTER_EMAIL', 'XDG_CONFIG_HOME'];
const saved: Record<string, string | undefined> = {};
let home = '';

beforeAll(() => {
    home = fs.mkdtempSync(path.join(os.tmpdir(), 'cp-golden-home-'));
    for (const k of SANDBOX_KEYS) saved[k] = process.env[k];
    fs.writeFileSync(path.join(home, 'gitconfig'), '');
    Object.assign(process.env, {
        HOME: home,
        XDG_CONFIG_HOME: path.join(home, '.config'),
        GIT_CONFIG_NOSYSTEM: '1',
        GIT_CONFIG_GLOBAL: path.join(home, 'gitconfig'),
        GIT_AUTHOR_NAME: 't',
        GIT_AUTHOR_EMAIL: 't@example.invalid',
        GIT_COMMITTER_NAME: 't',
        GIT_COMMITTER_EMAIL: 't@example.invalid',
    });
});

afterAll(() => {
    for (const k of SANDBOX_KEYS) {
        if (saved[k] === undefined) delete process.env[k];
        else process.env[k] = saved[k];
    }
    fs.rmSync(home, { recursive: true, force: true });
});

function walk(root: string, rel = ''): [string, string][] {
    const out: [string, string][] = [];
    for (const name of fs.readdirSync(path.join(root, rel)).sort()) {
        if (!rel && name === '.git') continue;
        const p = rel ? `${rel}/${name}` : name;
        const st = fs.statSync(path.join(root, p));
        if (st.isDirectory()) out.push(...walk(root, p));
        else out.push([p, st.size > 4096 ? `<${st.size} bytes>` : fs.readFileSync(path.join(root, p), 'utf8')]);
    }
    return out.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
}

async function runScenario(c: any): Promise<unknown> {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'cp-golden-'));
    try {
        const repo = path.join(tmp, 'repo');
        fs.mkdirSync(repo);
        const git = (cwd: string, ...args: string[]) => execFileSync('git', ['-C', cwd, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });
        if (c.files) {
            git(repo, 'init', '-q');
            for (const [p, text] of Object.entries(c.files as Record<string, string>)) {
                fs.mkdirSync(path.dirname(path.join(repo, p)), { recursive: true });
                fs.writeFileSync(path.join(repo, p), text);
            }
            if (c.exclude) fs.appendFileSync(path.join(repo, '.git', 'info', 'exclude'), c.exclude);
            git(repo, 'add', '-A');
            git(repo, 'commit', '-qm', 'init');
        }
        const at = (p: string) => (p.startsWith('@wt') ? path.join(tmp, 'wt', p.slice(4)) : path.join(repo, p));
        const cpDir = path.join(tmp, 'cp');
        let now = 1_765_000_000_000;
        const cps = new HerdrCheckpoints(cpDir, undefined, () => now);
        const snaps: string[] = [];
        let before: string | null = null;
        const treeOf = (op: any): string => (op.tree ?? (op.ref === 'before' ? before : snaps[op.ref])) ?? 'f'.repeat(40);
        const logFile = () => {
            const d = fs.readdirSync(cpDir).find(n => fs.existsSync(path.join(cpDir, n, 'HEAD')));
            return path.join(cpDir, d!, 'alma-checkpoints.jsonl');
        };
        const summary = (l: Checkpoint[]) => ({ n: l.length, first: l[0] ?? null, last: l[l.length - 1] ?? null });
        const out: unknown[] = [];
        for (const op of c.ops) {
            let r: unknown = null;
            try {
                switch (op.op) {
                    case 'write':
                        fs.mkdirSync(path.dirname(at(op.p)), { recursive: true });
                        fs.writeFileSync(at(op.p), op.size !== undefined ? Buffer.alloc(op.size, 120) : op.text);
                        break;
                    case 'rm':
                        fs.rmSync(at(op.p), { force: true });
                        break;
                    case 'tick':
                        now += op.ms;
                        break;
                    case 'worktree':
                        git(repo, 'worktree', 'add', '-q', '-b', 'side', path.join(tmp, 'wt'));
                        break;
                    case 'snapshot': {
                        const cp = await cps.snapshot(at(op.cwd));
                        if (cp) snaps.push(cp.tree);
                        r = cp;
                        break;
                    }
                    case 'list':
                        r = await cps.list(at(op.cwd));
                        break;
                    case 'listSummary':
                        r = summary(await cps.list(at(op.cwd)));
                        break;
                    case 'changes':
                        r = await cps.changes(at(op.cwd), treeOf(op));
                        break;
                    case 'restore': {
                        const res = await cps.restore(at(op.cwd), treeOf(op));
                        before = res.before.tree;
                        r = res;
                        break;
                    }
                    case 'files':
                        r = walk(op.root ? at(op.root) : repo);
                        break;
                    case 'status':
                        r = git(repo, 'status', '--porcelain');
                        break;
                    case 'seedLog': {
                        const lines: string[] = [];
                        for (let i = 0; i < op.n; i++) lines.push(JSON.stringify({ at: op.at0 + i * op.step, tree: (i % 16).toString(16).repeat(40) }));
                        fs.appendFileSync(logFile(), lines.join('\n') + '\n');
                        break;
                    }
                    case 'appendLog':
                        fs.appendFileSync(logFile(), op.text);
                        break;
                    case 'logText': {
                        const lines = fs.readFileSync(logFile(), 'utf8').split('\n');
                        r = { lines: lines.length, head: lines.slice(0, op.lines), tail: lines.slice(-op.lines) };
                        break;
                    }
                    case 'exclude': {
                        const d = fs.readdirSync(cpDir).find(n => fs.existsSync(path.join(cpDir, n, 'HEAD')));
                        r = fs.readFileSync(path.join(cpDir, d!, 'info', 'exclude'), 'utf8');
                        break;
                    }
                }
            } catch (err) {
                r = { error: String(err instanceof Error ? err.message : err) };
            }
            out.push({ op: op.op, r: JSON.parse(JSON.stringify(r ?? null)) });
        }
        return out;
    } finally {
        fs.rmSync(tmp, { recursive: true, force: true });
    }
}

async function runCase(c: any): Promise<unknown> {
    if (c.kind === 'for') return checkpointFor(c.list, c.after, c.before);
    return runScenario(c);
}

describe('checkpoints golden', () => {
    it('matches checkpoints-golden.jsonl', async () => {
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'checkpoints-cases.json'), 'utf8')).cases as any[];
        const lines: string[] = [];
        for (const c of cases) lines.push(JSON.stringify({ name: c.name, out: await runCase(c) }));
        if (process.env.HERDR_GOLDEN_UPDATE === '1') {
            fs.writeFileSync(GOLDEN, lines.join('\n') + '\n');
            return;
        }
        const want = fs.readFileSync(GOLDEN, 'utf8').trimEnd().split('\n');
        expect(lines.length).toBe(want.length);
        for (let i = 0; i < lines.length; i++) expect(lines[i], cases[i].name).toBe(want[i]);
    }, 300_000);
});
