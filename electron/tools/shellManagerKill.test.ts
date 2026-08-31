import { afterEach, describe, expect, it } from 'vitest';
import { getShellSnapshot, killShell, startBackgroundCommand } from './shellManager';

// Regression tests for the 0.4.13 background-shell report:
// 1. a background shell WITHOUT an explicit timeout must never be marked
//    timedOut (the old code inherited the 120s foreground default);
// 2. KillShell must still act when a signal was already sent but the process
//    survived (old code returned killed:false and did nothing);
// 3. an explicit timeout still kills and marks the shell timedOut.

const started: string[] = [];

async function waitFor(pred: () => boolean, ms = 8000): Promise<void> {
    const deadline = Date.now() + ms;
    while (!pred()) {
        if (Date.now() > deadline) throw new Error('timed out waiting for condition');
        await new Promise(r => setTimeout(r, 50));
    }
}

afterEach(() => {
    for (const id of started.splice(0)) {
        try {
            killShell(id);
        } catch {
            /* already gone */
        }
    }
});

describe('background shell timeout & kill semantics', () => {
    it('a shell with no timeout finishes normally and is never marked timedOut', async () => {
        const snap = await startBackgroundCommand('sleep 0.3; echo DONE');
        started.push(snap.id);
        await waitFor(() => getShellSnapshot(snap.id)?.running === false);
        const final = getShellSnapshot(snap.id)!;
        expect(final.timedOut).toBe(false);
        expect(final.exitCode).toBe(0);
        expect(final.stdout).toContain('DONE');
    });

    it('an explicit timeout kills the shell and marks it timedOut', async () => {
        const snap = await startBackgroundCommand('sleep 5; echo NEVER', undefined, 300);
        started.push(snap.id);
        await waitFor(() => getShellSnapshot(snap.id)?.running === false);
        const final = getShellSnapshot(snap.id)!;
        expect(final.timedOut).toBe(true);
        expect(final.stdout).not.toContain('NEVER');
    });

    it('killShell acts (escalates) even when a signal was already sent', async () => {
        // A shell that ignores SIGTERM: the first kill "succeeds" at the Node level
        // (process.killed=true) but the process lives on — the second call must
        // escalate instead of refusing.
        const snap = await startBackgroundCommand("trap '' TERM; sleep 20");
        started.push(snap.id);
        // Give the trap a moment to install.
        await new Promise(r => setTimeout(r, 300));
        const first = killShell(snap.id);
        expect(first.killed).toBe(true);
        expect(first.signal).toBe('SIGTERM');
        await new Promise(r => setTimeout(r, 200));
        if (getShellSnapshot(snap.id)?.running) {
            const second = killShell(snap.id);
            expect(second.killed).toBe(true);
            expect(second.signal).toBe('SIGKILL');
        }
        await waitFor(() => getShellSnapshot(snap.id)?.running === false, 10_000);
    });
});
