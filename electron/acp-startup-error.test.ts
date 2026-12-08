import { EventEmitter } from 'node:events';
import { describe, expect, it } from 'vitest';
import { AcpAgentExitedError, AcpAgentSpawnError, acpErrorMessage, acpStreamError, agyAcpMissingCliHint, acpStartupErrorText, acpStartupFailureText, probeAcpAgentStderr, watchAcpAgentExit } from './acp-startup-error';

// codex-acp 0.16.0 with `model_reasoning_effort = "max"` in ~/.codex/config.toml
// (reproduced against the real package): it prints this and exits 1 before
// answering initialize. The SDK inherits the agent's stderr, so the model
// fetch only ever said the agent "did not respond".
const CODEX_016_STDERR = [
    'npm warn deprecated @zed-industries/codex-acp@0.16.0: This package has been replaced by @agentclientprotocol/codex-acp. Please migrate to continue receiving updates.',
    'npm warn deprecated @zed-industries/codex-acp-darwin-arm64@0.16.0: This package has been replaced by @agentclientprotocol/codex-acp. Please migrate to continue receiving updates.',
    'Error: error loading config: /Users/me/.codex/config.toml:1:26: unknown variant `max`, expected one of `none`, `minimal`, `low`, `medium`, `high`, `xhigh`',
    '',
].join('\n');

function fakeChild() {
    const child = new EventEmitter() as EventEmitter & { exitCode: number | null; signalCode: NodeJS.Signals | null };
    child.exitCode = null;
    child.signalCode = null;
    return child;
}

describe('watchAcpAgentExit', () => {
    it('rejects as soon as the agent exits', async () => {
        const child = fakeChild();
        const watch = watchAcpAgentExit({ model: { agentProcess: child } }, 'codex-acp');
        child.emit('exit', 1, null);
        await expect(watch.promise).rejects.toBeInstanceOf(AcpAgentExitedError);
        await expect(watch.promise).rejects.toThrow('"codex-acp" exited before it was ready (exit code 1)');
    });

    it('rejects for an agent already gone, and never for a provider without one', async () => {
        const gone = fakeChild();
        gone.exitCode = 2;
        await expect(watchAcpAgentExit({ model: { agentProcess: gone } }, 'x').promise).rejects.toThrow('exit code 2');
        const none = watchAcpAgentExit({}, 'x');
        const outcome = await Promise.race([
            none.promise.then(
                () => 'settled',
                () => 'settled'
            ),
            new Promise(r => setTimeout(() => r('pending'), 20)),
        ]);
        expect(outcome).toBe('pending');
    });

    it('stops listening once disposed', () => {
        const child = fakeChild();
        const watch = watchAcpAgentExit({ model: { agentProcess: child } }, 'x');
        expect(child.listenerCount('exit')).toBe(1);
        expect(child.listenerCount('error')).toBe(1);
        watch.dispose();
        expect(child.listenerCount('exit')).toBe(0);
        expect(child.listenerCount('error')).toBe(0);
    });

    // A spawn that fails (npx missing from the agent's PATH) emits 'error' and no
    // 'exit': the model list waited 2×90s and said the agent "did not respond".
    it('rejects at once, naming the missing program, when the spawn fails', async () => {
        const child = fakeChild();
        const watch = watchAcpAgentExit({ model: { agentProcess: child } }, 'agy-acp');
        child.emit('error', Object.assign(new Error('spawn npx ENOENT'), { code: 'ENOENT', path: 'npx', syscall: 'spawn npx' }));
        await expect(watch.promise).rejects.toBeInstanceOf(AcpAgentSpawnError);
        await expect(watch.promise).rejects.toThrow('"agy-acp" could not be started: "npx" was not found (spawn npx ENOENT)');
        await expect(watch.promise).rejects.toMatchObject({ code: 'ENOENT', acpAgentSaid: true });
    });

    it('a real spawn of a missing program rejects instead of hanging', async () => {
        const { spawn } = await import('node:child_process');
        const child = spawn('/nonexistent/alma-acp-test-bin', [], { stdio: 'ignore' });
        const watch = watchAcpAgentExit({ model: { agentProcess: child } }, 'x');
        await expect(watch.promise).rejects.toThrow('"/nonexistent/alma-acp-test-bin" was not found');
        watch.dispose();
    });
});

describe('acpStartupErrorText', () => {
    it("keeps the agent's error, not npm's notices", () => {
        expect(acpStartupErrorText(CODEX_016_STDERR)).toBe(
            'Error: error loading config: /Users/me/.codex/config.toml:1:26: unknown variant `max`, expected one of `none`, `minimal`, `low`, `medium`, `high`, `xhigh`'
        );
    });

    it("falls back to the last lines, then npm's, and to nothing for silence", () => {
        expect(acpStartupErrorText('starting\nlistening on stdio\n')).toBe('starting\nlistening on stdio');
        expect(acpStartupErrorText('npm warn deprecated x@1: gone\n')).toBe('npm warn deprecated x@1: gone');
        expect(acpStartupErrorText('\x1b[31m\n\n')).toBeUndefined();
    });

    it('caps a long error', () => {
        const out = acpStartupErrorText(`Error: ${'x'.repeat(2000)}`, 100)!;
        expect(out.length).toBe(101);
        expect(out.startsWith('…')).toBe(true);
    });
});

describe('acpErrorMessage', () => {
    it('words a JSON-RPC error object the SDK rejects with', () => {
        expect(acpErrorMessage({ code: -32000, message: 'Authentication required' })).toBe('Authentication required');
        expect(acpErrorMessage({ code: -32603, message: 'Internal error', data: { details: 'config.toml: unknown variant `max`' } })).toBe(
            'Internal error: config.toml: unknown variant `max`'
        );
        expect(acpErrorMessage(new Error('boom'))).toBe('boom');
        expect(acpErrorMessage(42)).toBe('Unknown error');
    });
});

describe('acpStartupFailureText', () => {
    const launch = { command: 'npx', args: ['-y', '@zed-industries/codex-acp'] };

    it("reads the agent's stderr for an exit or a timeout", async () => {
        const probe = async () => CODEX_016_STDERR;
        expect(await acpStartupFailureText(new AcpAgentExitedError('codex-acp', 1, null), launch, probe)).toContain('unknown variant `max`');
        expect(await acpStartupFailureText(new Error('Timeout: "codex-acp" did not respond.'), launch, probe)).toContain('unknown variant `max`');
    });

    it('does not probe an error that already says what went wrong', async () => {
        let probed = false;
        const probe = async () => {
            probed = true;
            return CODEX_016_STDERR;
        };
        expect(await acpStartupFailureText({ code: -32000, message: 'Authentication required' }, launch, probe)).toBeUndefined();
        expect(probed).toBe(false);
    });
});

describe.skipIf(process.platform === 'win32')('probeAcpAgentStderr', () => {
    it("collects a real process's stderr until it exits", async () => {
        const out = await probeAcpAgentStderr(
            { command: process.execPath, args: ['-e', 'process.stderr.write("Error: bad config\\n"); process.exit(1)'] },
            5000
        );
        expect(out).toContain('Error: bad config');
    });

    it('kills an agent that keeps running, keeping what it said', async () => {
        const started = Date.now();
        const out = await probeAcpAgentStderr(
            { command: process.execPath, args: ['-e', 'process.stderr.write("warming up\\n"); setInterval(() => {}, 1000)'] },
            500
        );
        expect(out).toContain('warming up');
        expect(Date.now() - started).toBeLessThan(4000);
    });

    it('reports a command that cannot start', async () => {
        const out = await probeAcpAgentStderr({ command: '/nonexistent/codex-acp', args: [] }, 2000);
        expect(out).toMatch(/ENOENT/);
    });
});

describe('acpStreamError', () => {
    // #885: a session/prompt that fails with -32603 reaches the stream as the
    // JSON-RPC object, and only "Internal error" was ever shown.
    it("turns a JSON-RPC error object into an Error that says the agent's details", () => {
        const raw = { code: -32603, message: 'Internal error', data: { details: 'pty.node: cannot open shared object file' } };
        const e = acpStreamError(raw) as Error & { code?: unknown; data?: unknown };
        expect(e).toBeInstanceOf(Error);
        expect(e.message).toBe('Internal error: pty.node: cannot open shared object file');
        expect(e.code).toBe(-32603);
        expect(e.data).toEqual(raw.data);
    });
    it('passes Errors and other values through', () => {
        const err = new Error('x');
        expect(acpStreamError(err)).toBe(err);
        expect(acpStreamError('boom')).toBe('boom');
        expect(acpStreamError(undefined)).toBe(undefined);
    });
    // X: @involvements — an agy-acp row on Windows: the adapter's node-pty
    // (ConPTY) looked up a bare `agy` on Path without `.exe`, found nothing and
    // said "File not found: " with no file. The turn now says what to do.
    it('says how to fix an agy-acp turn whose agy CLI was not found', () => {
        const raw = { code: -32603, message: 'Internal error', data: { details: 'File not found: ' } };
        const e = acpStreamError(raw, 'agy-acp') as Error;
        expect(e.message.split('\n')[0]).toBe('Internal error: File not found:');
        expect(e.message).toContain('could not find the Antigravity CLI (agy.exe)');
        expect(e.message).toContain('AGY_BIN');
        const named = acpStreamError({ code: -32603, message: 'Internal error', data: { details: 'File not found: C:\\tools\\agy.exe' } }, 'agy-acp') as Error;
        expect(named.message).toContain('at "C:\\tools\\agy.exe"');
        // Only the adapter: `agy acp`'s own "File not found" is about something else.
        expect((acpStreamError(raw, 'agy') as Error).message).toBe('Internal error: File not found: ');
        expect((acpStreamError(raw) as Error).message).toBe('Internal error: File not found: ');
        expect(agyAcpMissingCliHint('agy-acp', 'Internal error: rate limited')).toBeUndefined();
        expect(agyAcpMissingCliHint('C:\\Users\\me\\AppData\\Roaming\\npm\\agy-acp.cmd', 'File not found: ')).toContain('agy.exe');
    });
});
