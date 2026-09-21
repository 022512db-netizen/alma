import { describe, expect, it } from 'vitest';

import {
    blockmapTotalSize,
    candidateBaseVersions,
    parseBaseSidecar,
    pickRescueArtifact,
    planDifferentialBase,
    serializeBaseSidecar,
    updaterCacheBaseDir,
} from './update-artifact';

const join = (...parts: string[]) => parts.join('/');

describe('updaterCacheBaseDir', () => {
    it('uses %LOCALAPPDATA% on Windows, never userData', () => {
        expect(updaterCacheBaseDir('win32', { LOCALAPPDATA: 'C:/Users/x/AppData/Local' }, 'C:/Users/x', join)).toBe('C:/Users/x/AppData/Local');
    });

    it('falls back to AppData/Local when %LOCALAPPDATA% is unset', () => {
        expect(updaterCacheBaseDir('win32', {}, 'C:/Users/x', join)).toBe('C:/Users/x/AppData/Local');
    });

    it('uses ~/Library/Caches on macOS', () => {
        expect(updaterCacheBaseDir('darwin', {}, '/Users/x', join)).toBe('/Users/x/Library/Caches');
    });

    it('honours XDG_CACHE_HOME on Linux and falls back to ~/.cache', () => {
        expect(updaterCacheBaseDir('linux', { XDG_CACHE_HOME: '/var/cache/me' }, '/home/x', join)).toBe('/var/cache/me');
        expect(updaterCacheBaseDir('linux', {}, '/home/x', join)).toBe('/home/x/.cache');
    });
});

describe('pickRescueArtifact', () => {
    const files = [
        { url: 'alma-0.4.33-win-x64.exe', sha512: 'win', size: 905042178 },
        { url: 'alma-0.4.33-mac-arm64.zip', sha512: 'mac-arm-zip', size: 788270730 },
        { url: 'alma-0.4.33-mac-arm64.dmg', sha512: 'mac-arm-dmg', size: 815794776 },
        { url: 'alma-0.4.33-mac-x64.zip', sha512: 'mac-x64-zip', size: 813870398 },
        { url: 'alma-0.4.33-linux-x64.AppImage', sha512: 'appimage', size: 891000000 },
    ];

    it('resumes the NSIS installer on Windows', () => {
        // The whole point of alma-releases "endless download on Windows": the
        // rescue used to be gated on darwin, so nothing here was resumable.
        expect(pickRescueArtifact('win32', 'x64', files)?.sha512).toBe('win');
    });

    it('resumes the arch-matched zip on macOS, not the dmg', () => {
        expect(pickRescueArtifact('darwin', 'arm64', files)?.sha512).toBe('mac-arm-zip');
        expect(pickRescueArtifact('darwin', 'x64', files)?.sha512).toBe('mac-x64-zip');
    });

    it('declines on Linux, where the installed format is not derivable from the feed', () => {
        expect(pickRescueArtifact('linux', 'x64', files)).toBeUndefined();
    });

    it('falls back to the only candidate when no filename carries the arch', () => {
        expect(pickRescueArtifact('win32', 'arm64', [{ url: 'alma-0.4.33-win-x64.exe', sha512: 'win' }])?.sha512).toBe('win');
    });
});

describe('differential base bookkeeping', () => {
    it('round-trips the sidecar and rejects garbage', () => {
        const text = serializeBaseSidecar({ version: '0.4.92', arch: 'arm64', size: 488919693 });
        expect(parseBaseSidecar(text)).toEqual({ version: '0.4.92', arch: 'arm64', size: 488919693 });
        expect(parseBaseSidecar('')).toBeNull();
        expect(parseBaseSidecar('{"version":"x"}')).toBeNull();
        expect(parseBaseSidecar('{"version":"0.4.1","size":0}')).toBeNull();
        expect(parseBaseSidecar('not json')).toBeNull();
    });

    it('walks the running version, the patches up to the offered one, then back', () => {
        expect(candidateBaseVersions('0.4.92', '0.4.95', 3)).toEqual(['0.4.92', '0.4.93', '0.4.94', '0.4.91', '0.4.90', '0.4.89']);
        expect(candidateBaseVersions('0.4.2', '0.5.0', 5)).toEqual(['0.4.2', '0.4.1', '0.4.0']);
        expect(candidateBaseVersions('garbage', '0.4.95')).toEqual(['garbage']);
    });

    it('sums a v2 blockmap', () => {
        expect(blockmapTotalSize({ version: '2', files: [{ name: 'file', offset: 0, sizes: [10, 20, 30] }] })).toBe(60);
        expect(blockmapTotalSize({ files: [] })).toBeNull();
        expect(blockmapTotalSize(null)).toBeNull();
    });

    it('trusts a sidecar that matches the file on disk', () => {
        const sidecar = { version: '0.4.91', arch: 'arm64', size: 100 };
        expect(planDifferentialBase('0.4.92', 'arm64', 100, sidecar, undefined)).toEqual({ kind: 'override', baseVersion: '0.4.91' });
        expect(planDifferentialBase('0.4.91', 'arm64', 100, sidecar, undefined)).toEqual({ kind: 'as-is' });
        // downloaded-but-not-restarted: base is newer than the running app
        expect(planDifferentialBase('0.4.92', 'arm64', 100, { ...sidecar, version: '0.4.93' }, undefined)).toEqual({ kind: 'override', baseVersion: '0.4.93' });
    });

    it('falls back to size identification when the sidecar is missing or stale', () => {
        const sidecar = { version: '0.4.91', arch: 'arm64', size: 100 };
        expect(planDifferentialBase('0.4.92', 'arm64', 200, sidecar, '0.4.90')).toEqual({ kind: 'override', baseVersion: '0.4.90' });
        expect(planDifferentialBase('0.4.92', 'arm64', 200, null, '0.4.92')).toEqual({ kind: 'as-is' });
        expect(planDifferentialBase('0.4.92', 'x64', 100, sidecar, '0.4.91')).toEqual({ kind: 'override', baseVersion: '0.4.91' });
    });

    it('disables the diff when the base cannot be identified, leaves it alone when unchecked', () => {
        expect(planDifferentialBase('0.4.92', 'arm64', 200, null, null)).toEqual({ kind: 'disable', reason: 'base version unknown' });
        expect(planDifferentialBase('0.4.92', 'arm64', 200, { version: '0.4.91', arch: 'arm64', size: 100 }, null).kind).toBe('disable');
        expect(planDifferentialBase('0.4.92', 'arm64', 200, null, undefined)).toEqual({ kind: 'as-is' });
        expect(planDifferentialBase('0.4.92', 'arm64', undefined, null, null)).toEqual({ kind: 'none' });
    });
});
