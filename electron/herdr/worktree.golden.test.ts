/**
 * The differential golden for workspace-dirs.ts and worktree.ts
 * (server-go/internal/herdr/wsdirs.go, worktree.go): every case in
 * testdata/worktree-cases.json run step by step, on a clock the case sets,
 * with fake runners for the worktree script and another machine's shell.
 * `HERDR_GOLDEN_UPDATE=1` writes worktree-golden.jsonl; otherwise the
 * output must equal it. The Go test (TestWorktreeGolden) compares its own
 * output to the same file, byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it, vi } from 'vitest';
import { HerdrWorkspaceDirs, normalizeWorkspaceDirs, withAddDirs } from './workspace-dirs';
import { GitRepoCache, hasGitUp, HerdrWorktreeSettings, makeWorktree, normalizeBase, parseWorktreeOutput, windowsPathOfMsys, WORKTREE_SCRIPT, WorktreeError } from './worktree';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'worktree-golden.jsonl');

type Json = any;

const failure = (e: unknown) => ({ error: e instanceof WorktreeError ? { code: e.code, message: e.message } : { message: (e as Error).message } });

function withPlatform<T>(platform: string | undefined, fn: () => T): T {
    if (!platform) return fn();
    const was = Object.getOwnPropertyDescriptor(process, 'platform')!;
    Object.defineProperty(process, 'platform', { value: platform });
    try {
        return fn();
    } finally {
        Object.defineProperty(process, 'platform', was);
    }
}

async function settle(): Promise<void> {
    for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r));
}

async function runCase(c: Json, dir: string): Promise<unknown> {
    let clock = 1_000_000_000_000;
    const now = vi.spyOn(Date, 'now').mockImplementation(() => clock);
    const at = (rel: string) => path.join(dir, rel);
    try {
        switch (c.op) {
            case 'norm':
                return withPlatform(c.platform, () => {
                    try {
                        return { r: normalizeWorkspaceDirs(c.input, c.main, c.home, c.platform === 'win32' ? path.win32 : path.posix) };
                    } catch (e) {
                        return failure(e);
                    }
                });
            case 'add': {
                const r = withAddDirs(c.kind, c.args, c.dirs);
                return { r, same: r === c.args };
            }
            case 'base':
                try {
                    return { r: normalizeBase(c.v) };
                } catch (e) {
                    return failure(e);
                }
            case 'parse':
                try {
                    return { r: parseWorktreeOutput(c.stdout, c.base) };
                } catch (e) {
                    return failure(e);
                }
            case 'msys':
                return { r: windowsPathOfMsys(c.p) };
            case 'script':
                return { r: WORKTREE_SCRIPT };
            case 'make': {
                const calls: unknown[] = [];
                try {
                    const r = await makeWorktree({
                        cwd: c.cwd,
                        base: c.base,
                        names: c.names,
                        machine: c.machine,
                        exec: c.exec
                            ? async (machine, line, timeoutS) => {
                                  calls.push(['exec', machine, line, timeoutS]);
                                  if (c.fail) throw new Error(c.fail);
                                  return { code: 0, stdout: Buffer.from(c.out) };
                              }
                            : undefined,
                        run: c.machine
                            ? undefined
                            : async (args, ms) => {
                                  calls.push(['run', args, ms]);
                                  if (c.fail) throw new Error(c.fail);
                                  return c.out;
                              },
                    });
                    return { r, calls };
                } catch (e) {
                    return { ...failure(e), calls };
                }
            }
            case 'gitUp': {
                for (const d of c.dirs ?? []) fs.mkdirSync(at(d), { recursive: true });
                for (const f of c.files ?? []) fs.writeFileSync(at(f), 'gitdir: x\n');
                return { r: c.cwds.map((x: string) => hasGitUp(at(x))) };
            }
            case 'settings':
                return withPlatform(c.platform, () => {
                    const file = at('state/worktree-settings.json');
                    if (c.file !== undefined) {
                        fs.mkdirSync(path.dirname(file), { recursive: true });
                        fs.writeFileSync(file, c.file);
                    }
                    let s = new HerdrWorktreeSettings(file);
                    const out: unknown[] = [];
                    for (const st of c.steps) {
                        if (st.now !== undefined) clock = st.now;
                        if (st.reload) s = new HerdrWorktreeSettings(file);
                        if (st.get) out.push(s.get(st.get[0], st.get[1]));
                        if (st.set)
                            try {
                                out.push(s.set(st.set[0], st.set[1], st.set[2]));
                            } catch (e) {
                                out.push(failure(e));
                            }
                        if (st.forget !== undefined) out.push(s.forget(st.forget) ?? null);
                    }
                    return { out, file: fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null };
                });
            case 'dirs': {
                const file = at('state/workspace-dirs.json');
                if (c.file !== undefined) {
                    fs.mkdirSync(path.dirname(file), { recursive: true });
                    fs.writeFileSync(file, c.file);
                }
                let d = new HerdrWorkspaceDirs(file);
                const out: unknown[] = [];
                for (const st of c.steps) {
                    if (st.reload) d = new HerdrWorkspaceDirs(file);
                    if (st.set) out.push(d.set(st.set[0], st.set[1]));
                    if (st.get !== undefined) out.push(d.get(st.get));
                    if (st.all) out.push(d.all());
                    if (st.any) out.push(d.any());
                }
                return { out, file: fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null };
            }
            case 'repos': {
                let changes = 0;
                let calls: unknown[] = [];
                const exec = async (machine: string, line: string, timeoutS: number) => {
                    calls.push([machine, line, timeoutS]);
                    const a = c.answers?.[machine];
                    if (!a || a === 'throw') throw new Error('unreachable');
                    return { code: a.code, stdout: Buffer.from(a.stdout) };
                };
                for (const d of c.dirs ?? []) fs.mkdirSync(at(d), { recursive: true });
                const cache = new GitRepoCache(
                    () => changes++,
                    () => (c.noExec ? null : exec),
                    c.ttl
                );
                const out: unknown[] = [];
                for (const st of c.steps) {
                    if (st.now !== undefined) clock = st.now;
                    if (st.answers) c.answers = st.answers;
                    calls = [];
                    const r = cache.isRepo(st.machine ? st.cwd : at(st.cwd), st.machine);
                    await settle();
                    out.push({ r, calls, changes });
                }
                return { out };
            }
        }
        throw new Error('unknown op ' + c.op);
    } finally {
        now.mockRestore();
    }
}

describe('workspace-dirs and worktree golden', () => {
    const cases = (JSON.parse(fs.readFileSync(path.join(TESTDATA, 'worktree-cases.json'), 'utf8')) as { cases: Json[] }).cases;
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'worktree-golden-')));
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
