import { describe, expect, it } from 'vitest';
import { countRunningBackgroundShells, killShell, startBackgroundCommand, trackGoBackgroundShell } from './shellManager';

// `alma thread wait` reads a thread with a running background shell as busy:
// its exit resumes the thread. Node's own shells and the Go server's (told
// over the bridge) both count, and only while they run.

describe('countRunningBackgroundShells', () => {
    it("counts the thread's running shells, Node's and Go's", async () => {
        const snap = await startBackgroundCommand('sleep 30', 'bg', undefined, 't-count');
        expect(countRunningBackgroundShells('t-count')).toBe(1);
        expect(countRunningBackgroundShells('t-other')).toBe(0);
        killShell(snap.id);
        await new Promise(r => setTimeout(r, 500));
        expect(countRunningBackgroundShells('t-count')).toBe(0);

        trackGoBackgroundShell('go-1', 't-count', true);
        trackGoBackgroundShell('go-2', 't-other', true);
        expect(countRunningBackgroundShells('t-count')).toBe(1);
        trackGoBackgroundShell('go-1', 't-count', false);
        expect(countRunningBackgroundShells('t-count')).toBe(0);
        expect(countRunningBackgroundShells('t-other')).toBe(1);
        trackGoBackgroundShell('go-2', '', false);
        expect(countRunningBackgroundShells('t-other')).toBe(0);
    }, 20_000);
});
