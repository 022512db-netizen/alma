import { mkdtempSync, mkdirSync, writeFileSync, chmodSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { BUILTIN_ACP_AGENTS, acpAgentKeyEnv, acpAuthMethodFor, buildAcpEnv, clearAcpProbeCaches, resolveAcpLaunch } from './acp-launch';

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

// A Command Code API key pasted on the provider goes to `commandcode acp` as
// COMMAND_CODE_API_KEY, in place of `cmd login` (Discord: ndemonctur).
describe('Command Code API key', () => {
    it('is passed as COMMAND_CODE_API_KEY', () => {
        expect(acpAgentKeyEnv('commandcode', ' cc-key ')).toEqual({ COMMAND_CODE_API_KEY: 'cc-key' });
        expect(buildAcpEnv('/usr/local/bin/commandcode', acpAgentKeyEnv('commandcode', 'cc-key'), ['acp']).COMMAND_CODE_API_KEY).toBe('cc-key');
    });
    it('is nothing without a key, or for another agent', () => {
        expect(acpAgentKeyEnv('commandcode', '')).toBeUndefined();
        expect(acpAgentKeyEnv('commandcode', undefined)).toBeUndefined();
        expect(acpAgentKeyEnv('gemini', 'k')).toBeUndefined();
        expect(acpAgentKeyEnv('cursor-agent', 'ck')).toEqual({ CURSOR_API_KEY: 'ck' });
    });
});

// `cursor-agent acp` answers session/new with "Authentication required" until
// it is told to use its `cursor-agent login` (Discord: AAA).
describe('Cursor CLI auth method', () => {
    it('defaults to cursor_login', () => {
        expect(acpAuthMethodFor('cursor-agent', undefined)).toBe('cursor_login');
        expect(acpAuthMethodFor('agent', '')).toBe('cursor_login');
    });
    it('keeps a configured method, and adds none for other agents', () => {
        expect(acpAuthMethodFor('cursor-agent', 'other')).toBe('other');
        expect(acpAuthMethodFor('gemini', undefined)).toBeUndefined();
        expect(acpAuthMethodFor('codex-acp', 'chatgpt')).toBe('chatgpt');
    });
});
