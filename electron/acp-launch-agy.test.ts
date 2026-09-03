import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from 'node:fs';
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

    it('drops PATH dirs whose `agy` is a shell shim, keeps the real binary', async () => {
        const { agyLaunchOverrides } = await import('./acp-launch');
        const pathValue = [shimDir, realDir, '/usr/bin'].join(path.delimiter);
        const overrides = agyLaunchOverrides(pathValue, {});
        const key = process.platform === 'win32' ? 'Path' : 'PATH';
        const newPath = overrides[key] ?? overrides.PATH;
        expect(newPath).toBeDefined();
        expect(newPath.split(path.delimiter)).toEqual([realDir, '/usr/bin']);
        expect(overrides.AGY_BIN).toBeUndefined();
    });

    it('leaves PATH untouched when no shim is present', async () => {
        const { agyLaunchOverrides } = await import('./acp-launch');
        const overrides = agyLaunchOverrides([realDir, '/usr/bin'].join(path.delimiter), {});
        expect(overrides).toEqual({});
    });

    it('honours an existing AGY_BIN from the user env', async () => {
        const { agyLaunchOverrides } = await import('./acp-launch');
        const pinned = path.join(realDir, 'agy');
        const overrides = agyLaunchOverrides(shimDir, { AGY_BIN: pinned });
        expect(overrides).toEqual({});
    });

    it('is a built-in agent with an npx fallback', async () => {
        const mod = await import('./acp-launch');
        mod.clearAcpProbeCaches();
        expect(mod.BUILTIN_ACP_AGENTS['agy-acp']).toMatchObject({ packageName: 'agy-acp', binName: 'agy-acp', defaultArgs: [] });
        expect(mod.getAcpInstallHint('agy-acp')).toContain('npm install -g agy-acp');
    });
});
