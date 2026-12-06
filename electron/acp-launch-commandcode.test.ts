import { mkdtempSync, mkdirSync, writeFileSync, chmodSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { BUILTIN_ACP_AGENTS, clearAcpProbeCaches, resolveAcpLaunch } from './acp-launch';

// Command Code serves ACP itself (`cmd acp`); the preset stores
// acpCommand 'commandcode', its bin that isn't Windows' cmd.exe (Discord: ndemonctur).
describe('Command Code ACP launch', () => {
    const savedPath = process.env.PATH;
    afterEach(() => {
        process.env.PATH = savedPath;
        clearAcpProbeCaches();
    });

    it.skipIf(process.platform === 'win32')('runs `command-code acp` through npx when it is not installed', () => {
        process.env.PATH = mkdtempSync(path.join(os.tmpdir(), 'acp-empty-'));
        clearAcpProbeCaches();
        const launch = resolveAcpLaunch('commandcode', ['acp']);
        expect(launch.launcher).toBe('npx');
        expect(launch.args).toEqual(['-y', 'command-code', 'acp']);
        expect(resolveAcpLaunch('commandcode').args).toEqual(['-y', 'command-code', 'acp']);
        expect(BUILTIN_ACP_AGENTS.commandcode.installHint).toBe('npm install -g command-code');
    });

    it.skipIf(process.platform === 'win32')('runs the installed commandcode bin with acp', () => {
        const dir = mkdtempSync(path.join(os.tmpdir(), 'acp-cc-'));
        mkdirSync(dir, { recursive: true });
        const bin = path.join(dir, 'commandcode');
        writeFileSync(bin, '#!/bin/sh\n');
        chmodSync(bin, 0o755);
        process.env.PATH = dir;
        clearAcpProbeCaches();
        const launch = resolveAcpLaunch('commandcode', ['acp']);
        expect(launch.launcher).toBe('local');
        expect(launch.args).toEqual(['acp']);
    });
});
