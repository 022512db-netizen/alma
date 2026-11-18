import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { describe, expect, it, vi } from 'vitest';
vi.mock('electron', async () => await import('../headless/electron-shim'));

// The Go turn runs Bash, BashOutput and KillShell itself on Windows when Node's
// shell is Git Bash (server-go/internal/turns/native_bash_windows.go). This
// records what Node's shellManager does there -- the spawn Node would hand Go
// (goNativeBashConfig), then foreground runs, timeouts that must end the whole
// tree, background shells with their caps, KillShell, and the approval
// analysis for Windows write targets -- and Go's TestNativeBashWindowsFixture
// (go:build windows) replays it on the same machine: every answer Go gives
// must be Node's; anything else must go to Node (bashWinCertain).
// Run on Windows only (win-run); UPDATE_NATIVE_BASH_WINDOWS=1 rewrites it.
const file = path.join(__dirname, '../../server-go/internal/turns/testdata/native_bash_windows.json');

const base = path.join(os.tmpdir(), 'alma-nbw');
const root = path.join(base, 'work');

vi.mock('./utils', async orig => ({ ...(await orig<typeof import('./utils')>()), getWorkspaceRoot: () => root, getWorkspaceHostId: () => null }));
vi.mock('../services/secretsService', () => ({
    secretsService: { getEnvSecrets: () => ({}), redactSecretValues: (s: string) => s, list: () => [] },
}));
vi.mock('../services/backgroundTaskResume', () => ({ notifyBackgroundTaskComplete: () => {} }));

const sleep = (ms: number) => new Promise(r => setTimeout(r, ms));

// Paths go into the fixture as {base}; Node's pid (in the CLI directory) as {pid}.
function unfill(s: string): string {
    const esc = (v: string) => JSON.stringify(v).slice(1, -1);
    const msys = (p: string) => `/${p[0].toLowerCase()}/${p.slice(3).replaceAll('\\', '/')}`;
    return s
        .replaceAll(`cli-${process.pid}`, 'cli-{pid}')
        .replaceAll(esc(base), '{base}')
        .replaceAll(esc(base.replaceAll('\\', '/')), '{basefwd}')
        .replaceAll(esc(msys(base)), '{msysbase}');
}

// Long output goes in as its UTF-16 length, its ends and a hash of its UTF-16.
function digest(s: string): unknown {
    if (s.length <= 4000) return s;
    return { len: s.length, head: s.slice(0, 40), tail: s.slice(-40), sha: createHash('sha256').update(Buffer.from(s, 'utf16le')).digest('hex') };
}

// The marker a grandchild writes 3s in, unless the kill reached it.
const late = (m: string) => `(sleep 3; echo late > ${m}) & `;

const fgCases: Array<{ cmd: string; timeoutMs?: number; mark?: string }> = [
    { cmd: 'echo hello' },
    { cmd: 'echo "a  b" \'c"d\' x\\\\y; echo $#' },
    { cmd: 'printf "%s|" "$0" "$@"; echo' },
    { cmd: "printf 'a\\r\\nb\\n'; printf 'c\\r\\n' >&2" },
    { cmd: 'cmd //c "echo hi"' },
    { cmd: 'cmd //c "echo 中文"' },
    { cmd: 'echo 中文 café 😀; echo 错误 >&2' },
    { cmd: "printf '\\xff\\xfe\\xc3(\\xe4\\xb8\\xe4\\xb8\\xad\\xf0\\x9f\\x98\\n'" },
    { cmd: "printf 'x\\xed\\xa0\\x80y\\xc0\\xafz\\xf4\\x90\\x80\\x80w\\n'" },
    { cmd: 'echo "[$ZED_dup|$zed_DUP|$NONASCII|$QUOTE|$CI|$DEBIAN_FRONTEND|$TMP|$TEMP|$TMPDIR]"' },
    { cmd: 'echo "${PATH%%:*}"' },
    { cmd: 'env | grep -E "^(ZED|zed|NONASCII|QUOTE|CI|DEBIAN|ALMA_)" ' },
    { cmd: 'cmd //c set | findstr /b /i "zed nonascii quote ci= debian"' },
    { cmd: 'pwd; cd; pwd -W 2>/dev/null; echo "$PWD"' },
    { cmd: '[ -p /dev/stdin ] && echo stdin-pipe || echo stdin-other; cat; echo "read:$?"' },
    { cmd: 'read x; echo "read:$? [$x]"' },
    { cmd: 'exit 3' },
    { cmd: 'echo out; echo err >&2; false' },
    { cmd: 'nonexistent-cmd-xyz' },
    { cmd: 'echo "$(printf "%0300d" 0)" | wc -c' },
    { cmd: 'echo start; sleep 30', timeoutMs: 2000 },
    { cmd: `${late('m-fg')}echo start; sleep 30`, timeoutMs: 1500, mark: 'm-fg' },
    { cmd: 'head -c 300000 /dev/zero | tr "\\0" x; echo; yes 中 | head -n 5000 | tr -d "\\n"' },
];

const bgCases: Array<{ cmd: string; timeoutMs?: number; killAfterMs?: number; mark?: string }> = [
    { cmd: 'echo bg; echo bgerr >&2; exit 4' },
    { cmd: 'head -c 250000 /dev/zero | tr "\\0" x; i=0; while [ $i -lt 21000 ]; do printf "ERRORLINE\\n"; i=$((i+1)); done >&2' },
    { cmd: 'yes 中 | head -n 210000 | tr -d "\\n"' },
    { cmd: 'yes 😀 | head -n 120000 | tr -d "\\n"' },
    { cmd: 'printf \'a\\r\\n\\xff\\xfeb\\n\'; cmd //c "echo 中文"' },
    { cmd: 'echo t; sleep 30', timeoutMs: 1500 },
    { cmd: `${late('m-bgt')}echo t; sleep 30`, timeoutMs: 1500, mark: 'm-bgt' },
    { cmd: `${late('m-kill')}echo k; sleep 30`, killAfterMs: 1000, mark: 'm-kill' },
];

// The approval analysis on Windows paths: needsPermission, or null (the AI decides).
const gateCases: Array<{ cmd: string; root?: string }> = [
    { cmd: 'echo hi > out.txt' },
    { cmd: 'echo hi > sub\\out.txt' },
    { cmd: 'echo hi > sub/../out.txt' },
    { cmd: 'echo hi > ..\\out.txt' },
    { cmd: 'echo hi > ../work/out.txt' },
    { cmd: 'echo hi > ../work2/out.txt' },
    { cmd: 'echo hi > {root}\\a.txt' },
    { cmd: 'echo hi > {rootfwd}/a.txt' },
    { cmd: 'echo hi > {ROOT}\\a.txt' },
    { cmd: 'echo hi > {root}' },
    { cmd: 'echo hi > {root}\\' },
    { cmd: 'echo hi > {msysroot}/a.txt' },
    { cmd: 'echo hi > /tmp/a.txt' },
    { cmd: 'echo hi > \\\\srv\\share\\a.txt' },
    { cmd: 'echo hi > C:a.txt' },
    { cmd: 'echo hi > Q:\\a.txt' },
    { cmd: 'echo hi > $HOME/a.txt' },
    { cmd: 'echo hi > ~/a.txt' },
    { cmd: 'echo hi >> log.txt' },
    { cmd: 'cat a > b; echo x > {root}\\..\\x' },
    { cmd: 'sed -i "s/a/b/" file.txt' },
    { cmd: 'sed -i "s/a/b/" C:\\Windows\\win.ini' },
    { cmd: 'echo hi > out.txt', root: '{root}\\' },
    { cmd: 'echo hi > OUT.txt', root: '{ROOT}' },
    { cmd: 'echo hi > a:b.txt' },
    { cmd: 'echo hi > nul' },
    { cmd: 'echo hi > sub\\con.txt' },
    { cmd: 'ls -la' },
    { cmd: 'rm -rf build' },
];

function fillRoot(s: string): string {
    return s
        .replaceAll('{ROOT}', root.toUpperCase())
        .replaceAll('{rootfwd}', root.replaceAll('\\', '/'))
        .replaceAll('{msysroot}', `/${root[0].toLowerCase()}/${root.slice(3).replaceAll('\\', '/')}`)
        .replaceAll('{root}', root);
}

describe.runIf(process.platform === 'win32')('native Bash on Windows fixture', () => {
    it('records what Node does', { timeout: 300_000 }, async () => {
        rmSync(base, { recursive: true, force: true });
        mkdirSync(root, { recursive: true });
        const saved = { ...process.env };
        // A controlled environment: what libuv requires, Windows' own Path
        // spelling, a non-ASCII value and a quote; ZED_dup here and zed_DUP in
        // the call's extras collide case-insensitively.
        const keep = ['Path', 'SystemRoot', 'SystemDrive', 'windir', 'ComSpec', 'PATHEXT', 'HOMEDRIVE', 'HOMEPATH', 'USERPROFILE', 'USERNAME', 'USERDOMAIN'];
        const env: Record<string, string> = {};
        for (const k of keep) env[k] = process.env[k] ?? ''; // process.env reads case-insensitively
        Object.assign(env, {
            LOGONSERVER: process.env.LOGONSERVER || '\\\\windows-pc',
            TEMP: process.env.TEMP || os.tmpdir(),
            ALMA_USER_DATA_DIR: path.join(base, 'userdata'),
            ZED_dup: 'upper',
            NONASCII: '中文 café',
            QUOTE: 'a"b\\c d',
        });
        for (const k of Object.keys(process.env)) delete process.env[k];
        Object.assign(process.env, env);
        try {
            const { getShellInfo } = await import('../shellDetector');
            const sm = await import('./shellManager');
            const { quickLocalAnalysis } = await import('./bash-analyzer');
            const shell = getShellInfo();
            expect(shell.type).toBe('bash');
            // goNativeBashConfig (server.ts).
            const full = { ...sm.getEnhancedEnv(), CI: '1', DEBIAN_FRONTEND: 'noninteractive' };
            const cfg = {
                shell: shell.path,
                shellArgs: shell.args,
                cliDir: sm.getRunningCliDirectory(),
                env: Object.fromEntries(Object.entries(full).filter((e): e is [string, string] => typeof e[1] === 'string')),
                scratchDir: sm.almaScratchDir(),
            };
            const extra = { zed_DUP: 'lower', ALMA_THREAD_ID: 'thread-1' };

            const fg: unknown[] = [];
            for (const c of fgCases) {
                const r = (await sm.runForegroundCommand(c.cmd, c.timeoutMs ?? 30_000, undefined, { env: extra, disableStallGuard: true })) as any;
                let marker: boolean | undefined;
                if (c.mark) {
                    await sleep(5000);
                    marker = existsSync(path.join(root, c.mark));
                }
                fg.push({ ...c, stdout: digest(r.stdout), stderr: digest(r.stderr), exitCode: r.exitCode, timedOut: r.timedOut, marker });
            }

            const bg: unknown[] = [];
            for (const c of bgCases) {
                const s0 = await sm.startBackgroundCommand(c.cmd, undefined, c.timeoutMs);
                let kill: unknown;
                if (c.killAfterMs) {
                    await sleep(c.killAfterMs);
                    kill = sm.killShell(s0.id);
                }
                const s = (await sm.waitForShellSnapshot(s0.id, 60_000))!;
                let marker: boolean | undefined;
                if (c.mark) {
                    await sleep(5000);
                    marker = existsSync(path.join(root, c.mark));
                }
                bg.push({
                    ...c,
                    kill,
                    stdout: digest(s.stdout),
                    stderr: digest(s.stderr),
                    stdoutTruncated: s.stdoutTruncated,
                    stderrTruncated: s.stderrTruncated,
                    running: s.running,
                    exitCode: s.exitCode ?? null,
                    signal: s.signal ?? null,
                    timedOut: s.timedOut,
                    marker,
                });
            }

            const gate = gateCases.map(c => {
                const r = quickLocalAnalysis(fillRoot(c.cmd), fillRoot(c.root ?? '{root}'));
                return { ...c, needsPermission: r ? r.needsPermission : null };
            });

            const out = unfill(JSON.stringify({ shell, cfg, extra, fg, bg, gate }, null, 1)) + '\n';
            if (process.env.UPDATE_NATIVE_BASH_WINDOWS === '1' || saved.UPDATE_NATIVE_BASH_WINDOWS === '1') writeFileSync(file, out);
            else expect(out).toBe(readFileSync(file, 'utf8'));
        } finally {
            for (const k of Object.keys(process.env)) delete process.env[k];
            Object.assign(process.env, saved);
        }
    });
});
