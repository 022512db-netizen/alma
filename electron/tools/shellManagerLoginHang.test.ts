import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterAll, describe, expect, it } from 'vitest';
import { _resetLoginProfileHung, runForegroundCommand } from './shellManager';

// Discord (Lifesign): every Bash call hung until SIGTERM, /bin/echo included,
// while the terminal panel worked. The login profile never returned, so no
// command ever started. After one silent kill the profile is probed; when it
// hangs, later commands run without -l.
describe.skipIf(process.platform === 'win32')('login profile that hangs', () => {
    const home = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-hang-home-'));
    const prevHome = process.env.HOME;
    for (const f of ['.zprofile', '.bash_profile', '.profile']) fs.writeFileSync(path.join(home, f), 'sleep 60\n');
    process.env.HOME = home;
    afterAll(() => {
        process.env.HOME = prevHome;
        _resetLoginProfileHung();
        fs.rmSync(home, { recursive: true, force: true });
    });

    it('is detected after a silent kill, and later commands skip it', async () => {
        const first = await runForegroundCommand('/bin/echo hello', 3_000, undefined, {});
        const run1 = first as Extract<typeof first, { timedOut: boolean }>;
        expect(run1.timedOut).toBe(true);
        expect(run1.stderr).toContain('login profile hangs');

        const second = await runForegroundCommand('/bin/echo hello', 10_000, undefined, {});
        const run2 = second as Extract<typeof second, { timedOut: boolean }>;
        expect(run2.timedOut).toBe(false);
        expect(run2.stdout.trim()).toBe('hello');
    }, 40_000);
});
