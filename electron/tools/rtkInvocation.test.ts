import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const fixture = vi.hoisted(() => ({ paths: new Set<string>(), shell: 'bash' as 'bash' | 'powershell' | 'cmd', hostId: null as string | null }));
vi.mock('node:fs', () => ({ existsSync: (file: string) => fixture.paths.has(file) }));
vi.mock('../shellDetector', () => ({ getShellInfo: () => ({ type: fixture.shell }) }));
vi.mock('./utils', () => ({ getWorkspaceHostId: () => fixture.hostId }));

const platformDescriptor = Object.getOwnPropertyDescriptor(process, 'platform')!;
const resourcesDescriptor = Object.getOwnPropertyDescriptor(process, 'resourcesPath');
function setRuntime(platform: string, resources: string) {
    Object.defineProperty(process, 'platform', { configurable: true, value: platform });
    Object.defineProperty(process, 'resourcesPath', { configurable: true, value: resources });
}
beforeEach(() => {
    vi.resetModules();
    fixture.paths.clear();
    fixture.shell = 'bash';
    fixture.hostId = null;
    setRuntime('darwin', '/Self App/Resources');
    fixture.paths.add('/Self App/Resources/rtk/rtk');
});
afterEach(() => {
    Object.defineProperty(process, 'platform', platformDescriptor);
    if (resourcesDescriptor) Object.defineProperty(process, 'resourcesPath', resourcesDescriptor);
    else delete (process as unknown as { resourcesPath?: string }).resourcesPath;
});

describe('actual RTK packaged invocation contract', () => {
    it('does not materialize every word of a large argument tail just to identify the leading command', async () => {
        const api = await import('./rtkBridge');
        const tail = 'self-fixture-arg '.repeat(60000);
        const eagerScan = vi.spyOn(String.prototype, 'matchAll').mockImplementation(() => {
            throw new Error('eager argument materialization is not allowed');
        });
        try {
            expect(api.maybeApplyRtk(`git status ${tail}`)).toBe(`'/Self App/Resources/rtk/rtk' git status ${tail.trimEnd()}`);
            expect(api.maybeApplyRtk(`echo ${tail}`)).toBe(`echo ${tail}`);
            expect(api.isRtkPrefixed(`TASK_LABEL=value '/Self App/Resources/rtk/rtk' git ${tail}`)).toBe(true);
        } finally {
            eagerScan.mockRestore();
        }
    });
    it('selects actual Electron Resources and uses a quoted executable, not a directory-prefix guess', async () => {
        const api = await import('./rtkBridge');
        expect(api.getRtkDir()).toBe('/Self App/Resources/rtk');
        const result = api.maybeApplyRtk('git status');
        expect(result).toBe("'/Self App/Resources/rtk/rtk' git status");
        expect(api.isRtkPrefixed(result)).toBe(true);
        expect(api.isRtkPrefixed('/Self App/Resources/rtk/not-rtk git status')).toBe(false);
    });
    it('rewrites nothing and gives a Go turn no RTK config when Settings turns RTK off', async () => {
        const api = await import('./rtkBridge');
        api.setRtkEnabledCheck(() => false);
        expect(api.maybeApplyRtk('git status')).toBe('git status');
        expect(api.rtkNativeConfig()).toBeNull();
        api.setRtkEnabledCheck(() => true);
        expect(api.maybeApplyRtk('git status')).toBe("'/Self App/Resources/rtk/rtk' git status");
        expect(api.rtkNativeConfig()?.prefix).toBe("'/Self App/Resources/rtk/rtk' ");
        api.setRtkEnabledCheck(() => {
            throw new Error('settings unreadable');
        });
        expect(api.maybeApplyRtk('git status')).toBe("'/Self App/Resources/rtk/rtk' git status");
    });
    it('keeps environment assignments before the executable', async () => {
        const api = await import('./rtkBridge');
        const result = api.maybeApplyRtk('TASK_LABEL=value TASK_MODE=plain git status');
        expect(result).toBe("TASK_LABEL=value TASK_MODE=plain '/Self App/Resources/rtk/rtk' git status");
        expect(api.isRtkPrefixed(result)).toBe(true);
    });
    it('preserves quoted assignment and explicit-program semantics rather than partially parsing them', async () => {
        const api = await import('./rtkBridge');
        for (const command of ['TASK_LABEL="hello world" git status', "TASK_LABEL='value' git status", '/usr/bin/git status', 'C:\\Tools\\git.exe status']) {
            expect(api.maybeApplyRtk(command)).toBe(command);
        }
    });
    it.each([
        'git',
        'npm',
        'pnpm',
        'yarn',
        'bun',
        'cargo',
        'grep',
        'rg',
        'find',
        'fd',
        'ls',
        'tree',
        'cat',
        'tsc',
        'eslint',
        'vitest',
        'jest',
        'pytest',
        'curl',
        'wget',
        'docker',
        'pip',
    ])('calls the implementation with a forced available binary for supported %s', async binary => {
        const api = await import('./rtkBridge');
        expect(api.maybeApplyRtk(`${binary} --version`)).toBe(`'/Self App/Resources/rtk/rtk' ${binary} --version`);
    });
    it.each(['python script.py', 'echo hello', 'cd /tmp && git status', 'cat file | grep word', 'git status; echo done', 'echo $(git status)'])(
        'leaves unsupported/compound commands byte-for-byte unchanged: %s',
        async command => {
            const api = await import('./rtkBridge');
            expect(api.maybeApplyRtk(command)).toBe(command);
        }
    );
    it('does not prefix local RTK paths or label output RTK-compressed for a remote workspace', async () => {
        fixture.hostId = 'self-remote';
        const api = await import('./rtkBridge');
        expect(api.maybeApplyRtk('git status')).toBe('git status');
        expect(api.isRtkPrefixed("'/Self App/Resources/rtk/rtk' git status")).toBe(false);
    });
    it('leaves commands executable normally when no binary exists', async () => {
        fixture.paths.clear();
        const api = await import('./rtkBridge');
        expect(api.getRtkDir()).toBeNull();
        expect(api.maybeApplyRtk('git status')).toBe('git status');
        expect(api.isRtkPrefixed('git status')).toBe(false);
    });
    it.each(['powershell', 'bash'] as const)('honors the selected Windows shell grammar: %s (not a Windows runtime test)', async shell => {
        setRuntime('win32', 'C:\\Self App\\resources');
        fixture.paths.clear();
        fixture.paths.add('C:\\Self App\\resources\\rtk\\rtk.exe');
        fixture.shell = shell;
        const api = await import('./rtkBridge');
        const expected = shell === 'powershell' ? "& 'C:\\Self App\\resources\\rtk\\rtk.exe' git status" : "'C:/Self App/resources/rtk/rtk.exe' git status";
        expect(api.maybeApplyRtk('git status')).toBe(expected);
        expect(api.isRtkPrefixed(expected)).toBe(true);
        if (shell === 'powershell') expect(api.maybeApplyRtk('TASK_LABEL=value git status')).toBe('TASK_LABEL=value git status');
    });
    it('does not emit POSIX syntax for legacy cmd', async () => {
        fixture.shell = 'cmd';
        const api = await import('./rtkBridge');
        expect(api.maybeApplyRtk('git status')).toBe('git status');
        expect(api.isRtkPrefixed('git status')).toBe(false);
    });
});

describe('rtk rewrite for commands that are not one simple invocation', () => {
    const fn = `rtk() { '/Self App/Resources/rtk/rtk' "$@"; }\n`;
    async function withRewrite(answers: Record<string, [number, string]>) {
        const api = await import('./rtkBridge');
        const calls: string[] = [];
        api.setRtkRewriteRunnerForTest((binary, command) => {
            expect(binary).toBe('/Self App/Resources/rtk/rtk');
            calls.push(command);
            const [status, stdout] = answers[command] ?? [1, ''];
            return { status, stdout };
        });
        return { api, calls };
    }

    it('runs a chain or pipe as rtk rewrite wrote it, with bare rtk pointed at the bundled binary', async () => {
        const { api, calls } = await withRewrite({
            'cd s && grep -rn hello .': [3, 'cd s && rtk grep -rn hello .\n'],
            'git status | head -5': [0, 'rtk git status | head -5\n'],
        });
        expect(api.applyRtk('cd s && grep -rn hello .')).toBe(`${fn}cd s && rtk grep -rn hello .`);
        expect(api.applyRtk('git status | head -5')).toBe(`${fn}rtk git status | head -5`);
        // The cleaner's whole-command check stays off for a rewrite.
        expect(api.maybeApplyRtk('git status | head -5')).toBe('git status | head -5');
        // Cached: the same command does not run rtk again.
        api.applyRtk('git status | head -5');
        expect(calls.filter(c => c === 'git status | head -5')).toHaveLength(1);
    });

    it('keeps the command on no rewrite, a deny rule, or a failing binary, and still prefers the simple prefix', async () => {
        const { api, calls } = await withRewrite({
            'echo hi | wc -l': [1, ''],
            'rm -rf x && git log': [2, ''],
            'ls && ls': [3, 'ls && ls\n'],
        });
        expect(api.applyRtk('echo hi | wc -l')).toBe('echo hi | wc -l');
        expect(api.applyRtk('rm -rf x && git log')).toBe('rm -rf x && git log');
        expect(api.applyRtk('ls && ls')).toBe('ls && ls');
        expect(api.applyRtk('git status')).toBe("'/Self App/Resources/rtk/rtk' git status");
        expect(calls).not.toContain('git status');
        api.setRtkRewriteRunnerForTest(() => {
            throw new Error('spawn failed');
        });
        expect(api.applyRtk('git log | head')).toBe('git log | head');
    });

    it('rewrites nothing in PowerShell, a remote workspace, or with RTK off; Go gets the binary', async () => {
        const { api, calls } = await withRewrite({ 'git log | head': [0, 'rtk git log | head'] });
        expect(api.rtkNativeConfig()?.binary).toBe('/Self App/Resources/rtk/rtk');
        api.setRtkEnabledCheck(() => false);
        expect(api.applyRtk('git log | head')).toBe('git log | head');
        api.setRtkEnabledCheck(() => true);
        fixture.hostId = 'remote-1';
        expect(api.applyRtk('git log | head')).toBe('git log | head');
        fixture.hostId = null;
        fixture.shell = 'powershell';
        expect(api.applyRtk('git log | head')).toBe('git log | head');
        expect(calls).toHaveLength(0);
    });

    it('applyRtkAsync deduplicates concurrent rewrites, caches results, and honors ALMA_SYNC_RTK_REWRITE=1', async () => {
        const { api } = await withRewrite({ 'git status && git diff': [0, 'rtk git status && rtk git diff\n'] });
        let asyncCalls = 0;
        let release!: () => void;
        const gate = new Promise<void>(r => {
            release = r;
        });
        api.setRtkRewriteAsyncRunnerForTest(async (_bin, cmd) => {
            asyncCalls++;
            await gate;
            return { status: 0, stdout: `rtk ${cmd}\n` };
        });
        try {
            const p1 = api.applyRtkAsync('git log | head -n 5');
            const p2 = api.applyRtkAsync('git log | head -n 5');
            expect(asyncCalls).toBe(1);
            release();
            const [r1, r2] = await Promise.all([p1, p2]);
            expect(r1).toBe(r2);
            expect(r1).toContain('rtk git log | head -n 5');
            // Subsequent call hits cache without invoking runner again.
            const r3 = await api.applyRtkAsync('git log | head -n 5');
            expect(r3).toBe(r1);
            expect(asyncCalls).toBe(1);
            // Rollback env delegates to sync runner.
            process.env.ALMA_SYNC_RTK_REWRITE = '1';
            const rSync = await api.applyRtkAsync('git status && git diff');
            expect(rSync).toContain('rtk git status && rtk git diff');
            expect(asyncCalls).toBe(1);
        } finally {
            delete process.env.ALMA_SYNC_RTK_REWRITE;
            api.setRtkRewriteAsyncRunnerForTest(null);
        }
    });
});
