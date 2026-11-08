import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {
    bundledClaudeCodeVersion,
    claudeAdapterLaunch,
    claudeCodeExecutableOverrides,
    clearClaudeVersionCache,
    compareClaudeVersions,
    decideClaudeCodeExecutable,
    FALLBACK_BUNDLED_CLAUDE_CODE_VERSION,
    findUserClaudeCli,
    npmCmdShimTarget,
    parseClaudeVersion,
    probeClaudeCliVersion,
} from './acp-claude-executable';

// Discord (ferock4669): the Claude ACP adapter ran its bundled Claude Code 2.1.197
// while the user's own `claude` was 2.1.318. Alma now points the adapter at the
// user's CLI via CLAUDE_CODE_EXECUTABLE — but only when it isn't older.

describe('version parsing and compare', () => {
    it('reads the version out of `claude --version`', () => {
        expect(parseClaudeVersion('2.1.318 (Claude Code)\n')).toBe('2.1.318');
        expect(parseClaudeVersion('garbage')).toBeNull();
        expect(parseClaudeVersion('')).toBeNull();
    });

    it('compares numerically, not lexically', () => {
        expect(compareClaudeVersions('2.1.318', '2.1.197')).toBeGreaterThan(0);
        expect(compareClaudeVersions('2.1.97', '2.1.197')).toBeLessThan(0);
        expect(compareClaudeVersions('2.10.0', '2.9.999')).toBeGreaterThan(0);
        expect(compareClaudeVersions('2.1.197', '2.1.197')).toBe(0);
        expect(compareClaudeVersions('3.0.0', '2.99.99')).toBeGreaterThan(0);
    });
});

describe('decideClaudeCodeExecutable', () => {
    const bundledVersion = '2.1.197';
    it('uses a newer CLI', () => {
        expect(decideClaudeCodeExecutable({ cli: { path: '/u/claude', version: '2.1.318' }, bundledVersion })).toEqual({
            executable: '/u/claude',
            reason: 'cli-newer',
        });
    });
    it('uses an equal CLI', () => {
        expect(decideClaudeCodeExecutable({ cli: { path: '/u/claude', version: '2.1.197' }, bundledVersion }).executable).toBe('/u/claude');
    });
    it('falls back to the bundled one for an older CLI', () => {
        expect(decideClaudeCodeExecutable({ cli: { path: '/u/claude', version: '2.1.100' }, bundledVersion })).toEqual({ reason: 'cli-older' });
    });
    it('falls back when there is no CLI or its version is unreadable', () => {
        expect(decideClaudeCodeExecutable({ cli: null, bundledVersion })).toEqual({ reason: 'no-cli' });
        expect(decideClaudeCodeExecutable({ cli: { path: '/u/claude', version: null }, bundledVersion })).toEqual({ reason: 'cli-version-unknown' });
    });
    it('never overrides a user-set CLAUDE_CODE_EXECUTABLE', () => {
        expect(decideClaudeCodeExecutable({ userOverride: '/mine/claude', cli: { path: '/u/claude', version: '9.9.9' }, bundledVersion })).toEqual({
            reason: 'user-override',
        });
    });
});

describe('claudeAdapterLaunch', () => {
    it('recognises local and npx launches on every platform shape', () => {
        expect(claudeAdapterLaunch('/usr/local/bin/acp-extension-claude')).toEqual({ kind: 'local', bin: '/usr/local/bin/acp-extension-claude' });
        expect(claudeAdapterLaunch('cmd.exe', ['/d', '/s', '/c', 'C:\\Users\\me\\AppData\\Roaming\\npm\\acp-extension-claude.cmd'])).toEqual({
            kind: 'local',
            bin: 'C:\\Users\\me\\AppData\\Roaming\\npm\\acp-extension-claude.cmd',
        });
        expect(claudeAdapterLaunch('npx', ['-y', 'acp-extension-claude'])).toEqual({ kind: 'npx' });
        expect(claudeAdapterLaunch('cmd.exe', ['/d', '/s', '/c', 'npx.cmd', '-y', 'acp-extension-claude@0.54.3'])).toEqual({ kind: 'npx' });
    });
    it('ignores other agents', () => {
        expect(claudeAdapterLaunch('/usr/local/bin/codex-acp')).toBeNull();
        expect(claudeAdapterLaunch('npx', ['-y', '@zed-industries/codex-acp'])).toBeNull();
        expect(claudeAdapterLaunch('npx', ['-y', 'agy-acp'])).toBeNull();
    });
});

describe('npmCmdShimTarget', () => {
    it('finds the native exe or cli.js an npm .cmd shim runs', () => {
        const shim = 'C:\\Users\\me\\AppData\\Roaming\\npm\\claude.cmd';
        const native =
            '@ECHO off\r\nGOTO start\r\n:find_dp0\r\nSET dp0=%~dp0\r\nEXIT /b\r\n:start\r\nSETLOCAL\r\nCALL :find_dp0\r\n"%dp0%\\node_modules\\@anthropic-ai\\claude-code\\bin\\claude.exe"   %*\r\n';
        expect(npmCmdShimTarget(shim, native)).toBe(path.join(path.dirname(shim), 'node_modules\\@anthropic-ai\\claude-code\\bin\\claude.exe'));
        const js =
            '@IF EXIST "%~dp0\\node.exe" (\r\n  "%~dp0\\node.exe"  "%~dp0\\node_modules\\@anthropic-ai\\claude-code\\cli.js" %*\r\n) ELSE (\r\n  node  "%~dp0\\node_modules\\@anthropic-ai\\claude-code\\cli.js" %*\r\n)';
        expect(npmCmdShimTarget(shim, js)).toBe(path.join(path.dirname(shim), 'node_modules\\@anthropic-ai\\claude-code\\cli.js'));
        expect(npmCmdShimTarget(shim, '@echo off\r\necho hi')).toBeNull();
    });
});

describe('with an installed adapter and CLI on disk', () => {
    let tmp: string;
    let binDir: string;
    let npxCache: string;
    const savedOverride = process.env.CLAUDE_CODE_EXECUTABLE;

    function writeAdapter(root: string, claudeCodeVersion: string): string {
        const pkgDir = path.join(root, 'node_modules', 'acp-extension-claude');
        mkdirSync(path.join(pkgDir, 'dist'), { recursive: true });
        writeFileSync(path.join(pkgDir, 'package.json'), JSON.stringify({ name: 'acp-extension-claude', version: '0.54.3' }));
        writeFileSync(path.join(pkgDir, 'dist', 'index.js'), '#!/usr/bin/env node\n', { mode: 0o755 });
        const sdkDir = path.join(root, 'node_modules', '@anthropic-ai', 'claude-agent-sdk');
        mkdirSync(sdkDir, { recursive: true });
        writeFileSync(path.join(sdkDir, 'package.json'), JSON.stringify({ name: '@anthropic-ai/claude-agent-sdk', claudeCodeVersion }));
        return pkgDir;
    }

    function writeClaude(dir: string, version: string): string {
        mkdirSync(dir, { recursive: true });
        const file = path.join(dir, process.platform === 'win32' ? 'claude.exe' : 'claude');
        writeFileSync(file, `#!/bin/sh\necho "${version} (Claude Code)"\n`, { mode: 0o755 });
        return file;
    }

    beforeEach(() => {
        tmp = mkdtempSync(path.join(os.tmpdir(), 'alma-claude-exe-'));
        binDir = path.join(tmp, 'bin');
        npxCache = path.join(tmp, 'npm-cache');
        delete process.env.CLAUDE_CODE_EXECUTABLE;
        clearClaudeVersionCache();
    });

    afterEach(() => {
        rmSync(tmp, { recursive: true, force: true });
        if (savedOverride === undefined) delete process.env.CLAUDE_CODE_EXECUTABLE;
        else process.env.CLAUDE_CODE_EXECUTABLE = savedOverride;
    });

    it('reads the bundled version from a local install and from the npx cache', () => {
        const pkgDir = writeAdapter(path.join(tmp, 'global'), '2.1.250');
        if (process.platform === 'win32') {
            // npm on Windows: <prefix>\acp-extension-claude.cmd beside <prefix>\node_modules
            const prefix = path.join(tmp, 'global');
            expect(bundledClaudeCodeVersion({ kind: 'local', bin: path.join(prefix, 'acp-extension-claude.cmd') }).version).toBe('2.1.250');
        } else {
            mkdirSync(binDir, { recursive: true });
            const link = path.join(binDir, 'acp-extension-claude');
            symlinkSync(path.join(pkgDir, 'dist', 'index.js'), link);
            expect(bundledClaudeCodeVersion({ kind: 'local', bin: link }).version).toBe('2.1.250');
        }

        writeAdapter(path.join(npxCache, '_npx', 'aaa'), '2.1.197');
        writeAdapter(path.join(npxCache, '_npx', 'bbb'), '2.1.260');
        expect(bundledClaudeCodeVersion({ kind: 'npx' }, npxCache).version).toBe('2.1.260');
        expect(bundledClaudeCodeVersion({ kind: 'npx' }, path.join(tmp, 'empty'))).toEqual({
            version: FALLBACK_BUNDLED_CLAUDE_CODE_VERSION,
            source: 'fallback',
        });
    });

    it('sets CLAUDE_CODE_EXECUTABLE to a newer CLI, falls back for an older one', async () => {
        const cli = writeClaude(binDir, 'ignored');
        const probe = (version: string) => async () => version;
        expect(findUserClaudeCli(binDir)).toBe(cli);

        const newer = await claudeCodeExecutableOverrides('npx', ['-y', 'acp-extension-claude'], {
            pathValue: binDir,
            npxCacheDir: npxCache,
            probeVersion: probe('2.1.318'),
        });
        expect(newer).toEqual({ CLAUDE_CODE_EXECUTABLE: cli });

        const older = await claudeCodeExecutableOverrides('npx', ['-y', 'acp-extension-claude'], {
            pathValue: binDir,
            npxCacheDir: npxCache,
            probeVersion: probe('2.1.100'),
        });
        expect(older).toEqual({});

        const none = await claudeCodeExecutableOverrides('npx', ['-y', 'acp-extension-claude'], {
            pathValue: path.join(tmp, 'nothing'),
            npxCacheDir: npxCache,
        });
        expect(none).toEqual({});
    });

    it('leaves a user-set CLAUDE_CODE_EXECUTABLE alone (process env or provider env)', async () => {
        writeClaude(binDir, 'ignored');
        const probe = async () => '9.9.9';
        expect(
            await claudeCodeExecutableOverrides('npx', ['-y', 'acp-extension-claude'], {
                pathValue: binDir,
                env: { CLAUDE_CODE_EXECUTABLE: '/mine' },
                probeVersion: probe,
            })
        ).toEqual({});
        process.env.CLAUDE_CODE_EXECUTABLE = '/mine';
        expect(await claudeCodeExecutableOverrides('npx', ['-y', 'acp-extension-claude'], { pathValue: binDir, probeVersion: probe })).toEqual({});
    });

    it('does nothing for other agents', async () => {
        writeClaude(binDir, 'ignored');
        expect(await claudeCodeExecutableOverrides('/usr/local/bin/codex-acp', [], { pathValue: binDir, probeVersion: async () => '9.9.9' })).toEqual({});
    });

    it.skipIf(process.platform === 'win32')('runs `claude --version` for real and caches it per path + mtime', async () => {
        const cli = writeClaude(binDir, '2.1.318');
        expect(await probeClaudeCliVersion(cli, binDir)).toBe('2.1.318');
        // Same file, same mtime → cached, even if the content were to change in place.
        expect(await probeClaudeCliVersion(cli, binDir)).toBe('2.1.318');
        // An upgrade rewrites the file (new mtime/size) → probed again.
        await new Promise(r => setTimeout(r, 20));
        writeFileSync(cli, '#!/bin/sh\necho "2.1.400 (Claude Code)"\n', { mode: 0o755 });
        expect(await probeClaudeCliVersion(cli, binDir)).toBe('2.1.400');

        const overrides = await claudeCodeExecutableOverrides('npx', ['-y', 'acp-extension-claude'], { pathValue: binDir, npxCacheDir: npxCache });
        expect(overrides).toEqual({ CLAUDE_CODE_EXECUTABLE: cli });
    });

    it.skipIf(process.platform === 'win32')('a CLI that hangs or fails reads as unknown, so the bundled one is kept', async () => {
        mkdirSync(binDir, { recursive: true });
        const cli = path.join(binDir, 'claude');
        writeFileSync(cli, '#!/bin/sh\nexit 3\n', { mode: 0o755 });
        expect(await probeClaudeCliVersion(cli, binDir)).toBeNull();
        expect(await claudeCodeExecutableOverrides('npx', ['-y', 'acp-extension-claude'], { pathValue: binDir, npxCacheDir: npxCache })).toEqual({});
    });
});
