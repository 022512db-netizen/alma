import { describe, expect, it } from 'vitest';
import { parseScreenLockStatus } from './screenLockSetting';

describe('parseScreenLockStatus', () => {
    it('reads "Never" as off', () => {
        expect(parseScreenLockStatus('2026-11-04 18:52:11.129 sysadminctl[21025:29933536] screenLock is off')).toBe('off');
    });

    it('reads a delay or immediate as on', () => {
        expect(parseScreenLockStatus('2026-11-04 18:52:11.129 sysadminctl[21025:29933536] screenLock delay is 300 seconds')).toBe('on');
        expect(parseScreenLockStatus('sysadminctl[1:2] screenLock delay is immediate\n')).toBe('on');
        expect(parseScreenLockStatus('screenLock delay is 5 seconds')).toBe('on');
    });

    it('anything else is unknown', () => {
        expect(parseScreenLockStatus('')).toBe('unknown');
        expect(parseScreenLockStatus('Unknown state for screenLock (foo)')).toBe('unknown');
    });
});
