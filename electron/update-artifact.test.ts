import { describe, expect, it } from 'vitest';

import { pickRescueArtifact, updaterCacheBaseDir } from './update-artifact';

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
