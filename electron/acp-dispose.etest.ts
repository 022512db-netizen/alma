/**
 * The leak these tests exist for: on Windows, ACP left "多个线程和 nodes 存活,
 * 内存爆炸" — agent processes accumulating until the machine ran out of memory.
 *
 * Two causes, both covered here. Alma sets `persistSession: true`, and the
 * provider's `cleanup()` starts with `if (persistSession) return;` — so every
 * teardown path was a no-op. And even a real `.kill()` only reaches the direct
 * child, which on Windows is the `npx` / `.cmd` wrapper, not the node process
 * doing the work.
 */
import { describe, it, expect, vi } from 'vitest';
import { planAcpKill, disposeAcpProvider } from './acp-dispose';

describe('planAcpKill', () => {
    it('takes the whole tree on Windows — the wrapper is not the agent', () => {
        expect(planAcpKill('win32', 4321)).toEqual({ command: 'taskkill', args: ['/pid', '4321', '/T', '/F'] });
    });

    it('leaves POSIX to the provider signal', () => {
        expect(planAcpKill('darwin', 4321)).toBeNull();
        expect(planAcpKill('linux', 4321)).toBeNull();
    });

    it('plans nothing without a usable pid', () => {
        expect(planAcpKill('win32', undefined)).toBeNull();
        expect(planAcpKill('win32', null)).toBeNull();
        expect(planAcpKill('win32', 0)).toBeNull();
        expect(planAcpKill('win32', -1)).toBeNull();
    });
});

describe('disposeAcpProvider', () => {
    function fakeProvider(pid?: number) {
        const calls: string[] = [];
        return {
            calls,
            provider: {
                agentProcess: pid === undefined ? null : { pid },
                cleanup: () => calls.push('cleanup'),
                forceCleanup: () => calls.push('forceCleanup'),
            },
        };
    }

    it('uses forceCleanup — cleanup() is the one that respects persistSession and does nothing', () => {
        const { calls, provider } = fakeProvider(11);
        disposeAcpProvider(provider, { platform: 'darwin', graceMs: 0 });
        expect(calls).toEqual(['forceCleanup']);
        expect(calls).not.toContain('cleanup');
    });

    it('falls back to cleanup only when forceCleanup is absent', () => {
        const calls: string[] = [];
        disposeAcpProvider({ cleanup: () => calls.push('cleanup') }, { platform: 'darwin', graceMs: 0 });
        expect(calls).toEqual(['cleanup']);
    });

    it('reads the pid BEFORE forceCleanup, which nulls agentProcess', () => {
        const run = vi.fn();
        const provider = {
            agentProcess: { pid: 4321 } as { pid: number } | null,
            forceCleanup() {
                provider.agentProcess = null;
            },
        };
        disposeAcpProvider(provider, { platform: 'win32', run, graceMs: 0 });
        expect(run).toHaveBeenCalledWith({ command: 'taskkill', args: ['/pid', '4321', '/T', '/F'] });
    });

    it('still kills the tree when forceCleanup throws — teardown runs on quit paths', () => {
        const run = vi.fn();
        const provider = {
            agentProcess: { pid: 99 },
            forceCleanup() {
                throw new Error('connection already closed');
            },
        };
        expect(() => disposeAcpProvider(provider, { platform: 'win32', run, graceMs: 0 })).not.toThrow();
        expect(run).toHaveBeenCalledOnce();
    });

    it('survives a provider that is null or has no teardown at all', () => {
        expect(() => disposeAcpProvider(null, { graceMs: 0 })).not.toThrow();
        expect(() => disposeAcpProvider({}, { graceMs: 0 })).not.toThrow();
    });

    it('escalates to SIGKILL on POSIX only after the grace period', async () => {
        vi.useFakeTimers();
        try {
            const signal = vi.fn();
            disposeAcpProvider({ agentProcess: { pid: 77 }, forceCleanup: () => {} }, { platform: 'darwin', signal, graceMs: 2000 });
            expect(signal).not.toHaveBeenCalled();
            vi.advanceTimersByTime(2000);
            expect(signal).toHaveBeenCalledWith(77, 'SIGKILL');
        } finally {
            vi.useRealTimers();
        }
    });

    it('does not SIGKILL a process that has already gone', () => {
        vi.useFakeTimers();
        try {
            const signal = vi.fn(() => {
                const err = new Error('no such process') as NodeJS.ErrnoException;
                err.code = 'ESRCH';
                throw err;
            });
            disposeAcpProvider({ agentProcess: { pid: 78 }, forceCleanup: () => {} }, { platform: 'darwin', signal, graceMs: 10 });
            expect(() => vi.advanceTimersByTime(10)).not.toThrow();
        } finally {
            vi.useRealTimers();
        }
    });

    it('does not double-kill on Windows: the tree kill replaces the SIGKILL follow-up', () => {
        vi.useFakeTimers();
        try {
            const signal = vi.fn();
            const run = vi.fn();
            disposeAcpProvider({ agentProcess: { pid: 5 }, forceCleanup: () => {} }, { platform: 'win32', run, signal, graceMs: 2000 });
            vi.advanceTimersByTime(5000);
            expect(run).toHaveBeenCalledOnce();
            expect(signal).not.toHaveBeenCalled();
        } finally {
            vi.useRealTimers();
        }
    });
});
