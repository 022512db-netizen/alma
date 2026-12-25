import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import { mkdtempSync, mkdirSync, writeFileSync, rmSync, existsSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';

vi.mock('node:child_process', () => ({
    execSync: () => '',
    spawn: vi.fn(),
}));

// Antigravity CLI adapter launch: the IDE ships a bash shim also named `agy`
// (~/.antigravity/antigravity/bin/agy) that opens the IDE window. agy-acp picks the
// first `agy` on PATH when neither AGY_BIN nor ~/.local/bin/agy exists, so Alma must
// keep that shim out of the adapter's PATH (or pin the real CLI via AGY_BIN).
describe('agy-acp launch env', () => {
    let tmp: string;
    let shimDir: string;
    let realDir: string;

    beforeEach(() => {
        tmp = mkdtempSync(path.join(os.tmpdir(), 'alma-agy-'));
        shimDir = path.join(tmp, 'ide', 'bin');
        realDir = path.join(tmp, 'real');
        mkdirSync(shimDir, { recursive: true });
        mkdirSync(realDir, { recursive: true });
        writeFileSync(path.join(shimDir, 'agy'), '#!/usr/bin/env bash\nexec open -a Antigravity "$@"\n', { mode: 0o755 });
        // A Go binary starts with an ELF/Mach-O header, never `#!`.
        writeFileSync(path.join(realDir, 'agy'), Buffer.from([0xcf, 0xfa, 0xed, 0xfe, 0x00, 0x00]), { mode: 0o755 });
    });

    afterEach(() => {
        rmSync(tmp, { recursive: true, force: true });
    });

    it('recognises the adapter both as a local bin and as the npx fallback', async () => {
        const { isAgyAcpLaunch } = await import('./acp-launch');
        expect(isAgyAcpLaunch('/usr/local/bin/agy-acp')).toBe(true);
        expect(isAgyAcpLaunch('C:\\Users\\me\\AppData\\Roaming\\npm\\agy-acp.cmd')).toBe(true);
        expect(isAgyAcpLaunch('npx', ['-y', 'agy-acp'])).toBe(true);
        expect(isAgyAcpLaunch('npx', ['-y', 'agy-acp@0.5.2'])).toBe(true);
        expect(isAgyAcpLaunch('npx', ['-y', '@google/gemini-cli', '--experimental-acp'])).toBe(false);
        expect(isAgyAcpLaunch('/usr/local/bin/codex-acp')).toBe(false);
    });

    it('pins the real binary when the IDE shim comes first on PATH', async () => {
        const { agyLaunchOverrides } = await import('./acp-launch');
        const pathValue = [shimDir, realDir, '/usr/bin'].join(path.delimiter);
        expect(agyLaunchOverrides(pathValue, {})).toEqual({ AGY_BIN: path.join(realDir, 'agy') });
    });

    it('drops an agy-only shim dir when no CLI agy is anywhere on PATH', async () => {
        const { agyLaunchOverrides } = await import('./acp-launch');
        const overrides = agyLaunchOverrides([shimDir, '/usr/bin'].join(path.delimiter), {});
        const key = process.platform === 'win32' ? 'Path' : 'PATH';
        expect((overrides[key] ?? overrides.PATH).split(path.delimiter)).toEqual(['/usr/bin']);
        expect(overrides.AGY_BIN).toBeUndefined();
    });

    // Homebrew's antigravity-cli cask: /opt/homebrew/bin/agy is a bash wrapper that execs
    // the Caskroom binary, and /opt/homebrew/bin also holds node and npx. Filtering it as a
    // "shim" took npx off the adapter's PATH: `spawn npx ENOENT` (Discord: SleepyJoe).
    it.skipIf(process.platform === 'win32')('treats a cask wrapper that execs the CLI as the CLI, and never drops its dir', async () => {
        const { agyLaunchOverrides, agyWrapperTarget } = await import('./acp-launch');
        const brewBin = path.join(tmp, 'homebrew', 'bin');
        const cask = path.join(tmp, 'Caskroom', 'antigravity-cli', '1.5.14');
        mkdirSync(brewBin, { recursive: true });
        mkdirSync(cask, { recursive: true });
        writeFileSync(path.join(cask, 'antigravity'), Buffer.from([0xcf, 0xfa, 0xed, 0xfe, 0x0c, 0x00]), { mode: 0o755 });
        writeFileSync(
            path.join(brewBin, 'agy'),
            `#!/bin/bash\nexport AGY_CLI_DISABLE_AUTO_UPDATE="true"\nexec "${path.join(cask, 'antigravity')}" "$@"\n`,
            { mode: 0o755 }
        );
        writeFileSync(path.join(brewBin, 'npx'), '#!/usr/bin/env node\n', { mode: 0o755 });
        writeFileSync(path.join(brewBin, 'node'), Buffer.from([0xcf, 0xfa, 0xed, 0xfe]), { mode: 0o755 });

        expect(agyWrapperTarget(path.join(brewBin, 'agy'))).toBe(path.join(cask, 'antigravity'));
        expect(agyWrapperTarget(path.join(shimDir, 'agy'))).toBeNull();
        // Alone on PATH: pinned by its full path, PATH left whole.
        expect(agyLaunchOverrides([brewBin, '/usr/bin'].join(path.delimiter), {})).toEqual({ AGY_BIN: path.join(brewBin, 'agy') });
        // Behind the IDE shim: the wrapper is pinned (keeping its env), PATH is left whole.
        expect(agyLaunchOverrides([shimDir, brewBin, '/usr/bin'].join(path.delimiter), {})).toEqual({ AGY_BIN: path.join(brewBin, 'agy') });
    });

    it.skipIf(process.platform === 'win32')('never drops a shim dir that holds other tools', async () => {
        const { agyLaunchOverrides } = await import('./acp-launch');
        writeFileSync(path.join(shimDir, 'npx'), '#!/usr/bin/env node\n', { mode: 0o755 });
        expect(agyLaunchOverrides([shimDir, '/usr/bin'].join(path.delimiter), {})).toEqual({});
    });

    it('does not take a VS Code-style launcher for the CLI', async () => {
        const { agyWrapperTarget } = await import('./acp-launch');
        const ide = path.join(tmp, 'ide2');
        mkdirSync(ide, { recursive: true });
        writeFileSync(path.join(ide, 'Electron'), Buffer.from([0xcf, 0xfa, 0xed, 0xfe]), { mode: 0o755 });
        writeFileSync(
            path.join(ide, 'agy'),
            `#!/usr/bin/env bash\nELECTRON_RUN_AS_NODE=1 exec "${path.join(ide, 'Electron')}" "$CLI" "$@"\n`,
            { mode: 0o755 }
        );
        expect(agyWrapperTarget(path.join(ide, 'agy'))).toBeNull();
    });

    // X: @involvements — the adapter runs agy in node-pty, and on Windows ConPTY
    // looks a bare `agy` up on Path without `.exe`: with agy.exe on PATH but not
    // pinned, every turn failed with "Internal error: File not found: ". A CLI
    // agy on PATH is now always handed over by its full path, PATH left whole.
    it('pins the CLI agy on PATH by its full path even with no shim before it', async () => {
        const { agyLaunchOverrides } = await import('./acp-launch');
        const overrides = agyLaunchOverrides([realDir, '/usr/bin'].join(path.delimiter), {});
        expect(overrides).toEqual({ AGY_BIN: path.join(realDir, 'agy') });
        expect(path.isAbsolute(overrides.AGY_BIN)).toBe(true);
    });

    it('honours an existing AGY_BIN from the user env', async () => {
        const { agyLaunchOverrides } = await import('./acp-launch');
        const pinned = path.join(realDir, 'agy');
        const overrides = agyLaunchOverrides(shimDir, { AGY_BIN: pinned });
        expect(overrides).toEqual({});
    });

    it.skipIf(process.platform === 'win32')('launches the npx fallback by absolute path', async () => {
        const mod = await import('./acp-launch');
        const savedPath = process.env.PATH;
        const nodeBin = path.join(tmp, 'nodebin');
        mkdirSync(nodeBin, { recursive: true });
        writeFileSync(path.join(nodeBin, 'npx'), '#!/usr/bin/env node\n', { mode: 0o755 });
        try {
            process.env.PATH = nodeBin;
            mod.clearAcpProbeCaches();
            const launch = mod.resolveAcpLaunch('agy-acp');
            expect(launch.launcher).toBe('npx');
            expect(path.isAbsolute(launch.command)).toBe(true);
            expect(path.basename(launch.command)).toBe('npx');
            expect(launch.args).toEqual(['-y', 'agy-acp']);
            expect(mod.isAgyAcpLaunch(launch.command, launch.args)).toBe(true);
        } finally {
            process.env.PATH = savedPath;
            mod.clearAcpProbeCaches();
        }
    });

    it('is a built-in agent with an npx fallback', async () => {
        const mod = await import('./acp-launch');
        mod.clearAcpProbeCaches();
        expect(mod.BUILTIN_ACP_AGENTS['agy-acp']).toMatchObject({ packageName: 'agy-acp', binName: 'agy-acp', defaultArgs: [] });
        expect(mod.getAcpInstallHint('agy-acp')).toContain('npm install -g agy-acp');
    });

    // agy 1.5.1+ serves ACP itself (`agy acp`), the preset since 0.4.1462 (Discord: 思维怪怪).
    it('runs the CLI agy, never the IDE shim, for a native `agy acp` row', async () => {
        const mod = await import('./acp-launch');
        const official = mod.defaultAgyBinaryPath();
        const want = existsSync(official) ? official : path.join(realDir, 'agy');
        expect(mod.resolveAgyCliPath([shimDir, realDir].join(path.delimiter), {})).toBe(want);
        expect(mod.resolveAgyCliPath(shimDir, { AGY_BIN: path.join(realDir, 'agy') })).toBe(path.join(realDir, 'agy'));
        if (!existsSync(official)) expect(mod.resolveAgyCliPath(shimDir, {})).toBeNull();
        expect(mod.isAgyCommand('agy')).toBe(true);
        expect(mod.isAgyCommand('agy-acp')).toBe(true);
        expect(mod.isAgyCommand('C:\\tools\\agy.exe')).toBe(true);
        expect(mod.isAgyCommand('gemini')).toBe(false);
        expect(mod.getAcpInstallHint('agy')).toContain('antigravity.google/cli');
        const savedPath = process.env.PATH;
        try {
            process.env.PATH = [shimDir, realDir].join(path.delimiter);
            const launch = mod.resolveAcpLaunch('agy');
            expect(launch.command).not.toBe(path.join(shimDir, 'agy'));
            expect(launch.args).toEqual(['acp']);
            expect(launch.source).toBe('agy-cli');
            expect(mod.resolveAcpLaunch('agy', ['acp', '--sandbox']).args).toEqual(['acp', '--sandbox']);
        } finally {
            process.env.PATH = savedPath;
        }
    });

    it('matches only official agy commands and exact python -u bridge scripts in isAgyInteraction', async () => {
        const mod = await import('./acp-launch');
        expect(mod.isAgyInteraction('agy')).toBe(true);
        expect(mod.isAgyInteraction('agy-acp')).toBe(true);
        expect(mod.isAgyInteraction('C:\\tools\\agy.exe')).toBe(true);
        expect(mod.isAgyInteraction('/usr/local/bin/agy-acp')).toBe(true);

        expect(mod.isAgyInteraction('python', ['-u', '/opt/bridge/agy_acp_v11.py'])).toBe(true);
        expect(mod.isAgyInteraction('/venv/bin/python', ['-B', '/Users/me/Desktop/服务器/acp/agy_acp_v11.py'])).toBe(true);
        expect(mod.isAgyInteraction('python', ['-B', 'other.py'])).toBe(false);
        expect(mod.isAgyInteraction('python', ['-B', '-c', 'agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '/Users/me/agy_acp_run_v11.py', '--stdio'])).toBe(true);
        expect(mod.isAgyInteraction('/opt/homebrew/bin/python3.12', ['-u', 'agy_acp_v11.py'])).toBe(true);
        expect(mod.isAgyInteraction('C:\\Python312\\python.exe', ['-u', 'C:\\bridge\\agy_acp_v11.py'])).toBe(true);
        expect(mod.isAgyInteraction('D:\\venv\\Scripts\\python3.12.exe', ['-u', 'D:\\bridge\\agy_acp_run_v11.py'])).toBe(true);
        expect(mod.isAgyInteraction('Python3.exe', ['-u', 'D:\\bridge\\agy_acp_v11.py'])).toBe(true);

        // 原 isAgyCommand 保持不变，不识别 Python 桥接
        expect(mod.isAgyCommand('python3')).toBe(false);

        // 绝不误认其他 Python、-c/-m、缺 -u 或非精确脚本名
        expect(mod.isAgyInteraction('python3.11', ['-u', '/opt/bridge/agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python2', ['-u', '/opt/bridge/agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('mypython', ['-u', '/opt/bridge/agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('py', ['-u', '/opt/bridge/agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-c', 'agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-m', 'agy_acp_v11'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '-c', 'agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '-m', 'agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['/opt/bridge/agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-B', '-u', '/opt/bridge/agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '-B', '/opt/bridge/agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '/opt/bridge/other.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '/opt/bridge/my_agy_acp_v11.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '/opt/bridge/agy_acp_v11.py.bak'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '/opt/bridge/agy_acp_v12.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '/opt/bridge/agy_acp_v11.py/evil.py'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '/opt/bridge/agy_acp_v11.py/'])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u', '/opt/bridge/AGY_ACP_V11.PY'])).toBe(false);
        expect(mod.isAgyInteraction('python3', [])).toBe(false);
        expect(mod.isAgyInteraction('python3', ['-u'])).toBe(false);
        expect(mod.isAgyInteraction('python3')).toBe(false);
        expect(mod.isAgyInteraction('python3', null)).toBe(false);
        expect(mod.isAgyInteraction('C:\\bridge\\agy_acp_v11.py')).toBe(false);
        expect(mod.isAgyInteraction('gemini', ['-u', '/opt/bridge/agy_acp_v11.py'])).toBe(false);

        // 内置远程 ACP 命令与 alma-server remote-acp-stdio 子命令识别
        expect(mod.isAgyInteraction('remote-acp')).toBe(true);
        expect(mod.isAgyInteraction('alma-remote-acp')).toBe(true);
        expect(mod.isAgyInteraction('agy-remote')).toBe(true);
        expect(mod.isAgyInteraction('agy-remote-acp')).toBe(true);
        expect(mod.isAgyInteraction('__alma_remote_acp__')).toBe(true);
        expect(mod.isAgyInteraction('C:\\tools\\AGY-REMOTE.EXE')).toBe(true);
        expect(mod.isAgyInteraction('/Applications/Alma.app/Contents/Resources/alma-server/go/alma-server', ['remote-acp-stdio'])).toBe(true);
        expect(mod.isAgyInteraction('C:\\Program Files\\Alma\\go\\alma-server.exe', ['remote-acp-stdio'])).toBe(true);
        expect(mod.isAgyInteraction('alma-server', ['serve'])).toBe(false);
        expect(mod.isAgyInteraction('alma-server', [])).toBe(false);
        expect(mod.isAgyInteraction('node', ['remote-acp-stdio'])).toBe(false);
        expect(mod.isAgyCommand('remote-acp')).toBe(false);
        expect(mod.isAgyCommand('alma-server')).toBe(false);
    });
});
