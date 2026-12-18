import { describe, expect, it } from 'vitest';
import { getShellSnapshot, killShell, runForegroundCommand, waitForShellSnapshot } from './shellManager';

// An auto-promoted command used to drop its deadline and run unbounded: a
// scheduled task's `grep -r` over OneDrive was promoted at 60s, the turn
// ended, and the grep went on for 10+ minutes pulling online-only files down
// (Discord: 烟尘锁清秋). Nobody asked for it in the background, so it now gets
// the longest foreground budget in all; run_in_background stays unbounded.

describe('auto-promoted command ceiling', () => {
    it('stops a promoted command once it has run promotedMaxMs in all', async () => {
        const result = await runForegroundCommand('sleep 30', 120_000, undefined, {
            autoPromoteMs: 200,
            dropTimeoutOnPromote: true,
            promotedMaxMs: 800,
        });
        expect('promoted' in result).toBe(true);
        const id = (result as Extract<typeof result, { promoted: true }>).snapshot.id;
        let snap = getShellSnapshot(id);
        for (let i = 0; i < 40 && snap?.running; i++) snap = await waitForShellSnapshot(id, 250);
        expect(snap?.running).toBe(false);
        expect(snap?.timedOut).toBe(true);
    }, 20_000);

    it('keeps the old unbounded promotion when no ceiling is given', async () => {
        const result = await runForegroundCommand('sleep 30', 120_000, undefined, { autoPromoteMs: 200, dropTimeoutOnPromote: true });
        const id = (result as Extract<typeof result, { promoted: true }>).snapshot.id;
        await new Promise((r) => setTimeout(r, 1200));
        expect(getShellSnapshot(id)?.running).toBe(true);
        killShell(id);
    }, 20_000);
});
