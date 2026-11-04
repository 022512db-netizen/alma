/**
 * The Mac's own "Require password after screen saver begins or display is
 * turned off" setting (System Settings > Lock Screen), as `sysadminctl
 * -screenLock status` reports it. Reading it needs no admin rights.
 *
 * A Mac set to "Never" never locks by itself, so Alma must not lock it either
 * when the phone that unlocked it goes away: its owner chose a desk that stays
 * open, and a re-lock there turns every phone visit into a lock screen.
 */
import { execFile } from 'node:child_process';

export type ScreenLockSetting = 'off' | 'on' | 'unknown';

/** sysadminctl writes its answer to stderr, timestamped like NSLog. */
export function parseScreenLockStatus(output: string): ScreenLockSetting {
    if (/screenLock is off\b/i.test(output)) return 'off';
    if (/screenLock delay is (immediate|\d+ seconds?)/i.test(output)) return 'on';
    return 'unknown';
}

export function readScreenLockSetting(timeoutMs = 3000): Promise<ScreenLockSetting> {
    if (process.platform !== 'darwin') return Promise.resolve('unknown');
    return new Promise(resolve => {
        execFile('/usr/sbin/sysadminctl', ['-screenLock', 'status'], { timeout: timeoutMs }, (_err, stdout, stderr) => {
            resolve(parseScreenLockStatus(`${stdout ?? ''}\n${stderr ?? ''}`));
        });
    });
}
