import { describe, expect, it } from 'vitest';
import { killAllForegroundProcesses, runForegroundCommand } from './shellManager';

// Stopping one thread's generation killed every foreground command in the
// app: the main conversation running `alma personal stop` on a background run
// killed its own command, and every other run's, with the run it stopped.

describe('foreground kill on stop', () => {
    it("kills only the stopped thread's commands", async () => {
        const mine = runForegroundCommand('sleep 1.5; echo MINE', 30_000, undefined, { env: { ALMA_THREAD_ID: 't-stop' } });
        const other = runForegroundCommand('sleep 1.5; echo OTHER', 30_000, undefined, { env: { ALMA_THREAD_ID: 't-other' } });
        await new Promise(r => setTimeout(r, 300));
        killAllForegroundProcesses('t-stop');
        const [a, b] = (await Promise.all([mine, other])) as Extract<Awaited<typeof mine>, { exitCode: number }>[];
        expect(a.stdout).not.toContain('MINE');
        expect(b.exitCode).toBe(0);
        expect(b.stdout).toContain('OTHER');
    }, 20_000);
});
