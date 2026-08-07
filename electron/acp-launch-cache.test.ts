import { describe, expect, it, vi, beforeEach } from 'vitest';

// Count how many synchronous child processes the probes actually spawn.
const execCalls: string[] = [];
vi.mock('node:child_process', () => ({
    execSync: (cmd: string) => {
        execCalls.push(cmd);
        return '';
    },
    spawn: vi.fn(),
}));

describe('ACP probe caching', () => {
    beforeEach(() => {
        execCalls.length = 0;
    });

    it('probes the PATH once per command, not once per launch', async () => {
        const mod = await import('./acp-launch');
        mod.clearAcpProbeCaches();
        for (let i = 0; i < 5; i++) mod.resolveAcpCommand('some-acp-agent');
        // Without caching this is 5 synchronous child processes on the main
        // thread — each up to a 5s freeze, which is the Windows hang.
        expect(execCalls.length).toBeLessThanOrEqual(1);
    });
});
