/**
 * Pure helpers shared by the auto-updater. They exist as their own module
 * because both encode a *platform branch*, and a wrong platform branch is
 * exactly the failure that shipped: the resumable-download rescue and the
 * pre-warm were gated on `darwin`, so every Windows user fell back to
 * electron-updater's own downloader — which restarts from byte 0 on each
 * dropped connection. With a ~900MB NSIS installer that never finishes.
 */

export type UpdatePlatform = NodeJS.Platform | string;

/**
 * electron-updater's updater cache lives at
 * `{getAppCacheDir()}/{updaterCacheDirName}`, where getAppCacheDir() is
 * `%LOCALAPPDATA%` on Windows, `~/Library/Caches` on macOS and
 * `$XDG_CACHE_HOME` (falling back to `~/.cache`) elsewhere.
 *
 * It is NOT `app.getPath('userData')`. Staging a rescued download into — or
 * clearing a bad download out of — userData on Windows touches a directory the
 * updater never reads, which is why the "checksum mismatch, clear cache and
 * retry" path used to re-download the whole installer and fail identically.
 */
export function updaterCacheBaseDir(
    platform: UpdatePlatform,
    env: Record<string, string | undefined>,
    home: string,
    joinPath: (...parts: string[]) => string
): string {
    if (platform === 'win32') return env.LOCALAPPDATA || joinPath(home, 'AppData', 'Local');
    if (platform === 'darwin') return joinPath(home, 'Library', 'Caches');
    return env.XDG_CACHE_HOME || joinPath(home, '.cache');
}

export interface UpdateArtifact {
    url: string;
    sha512?: string;
    size?: number;
}

/**
 * Picks the artifact the platform's updater actually installs from: MacUpdater
 * uses the zip, NsisUpdater the .exe. Linux returns undefined on purpose —
 * which artifact matches the running install (AppImage vs deb vs rpm) cannot
 * be derived from the feed alone, so there is nothing safe to resume.
 */
export function pickRescueArtifact<T extends UpdateArtifact>(platform: UpdatePlatform, arch: string, files: readonly T[]): T | undefined {
    const extension = platform === 'darwin' ? '.zip' : platform === 'win32' ? '.exe' : null;
    if (extension === null) return undefined;
    const candidates = files.filter(file => file.url.endsWith(extension));
    return candidates.find(file => file.url.includes(`-${arch}`)) ?? candidates[0];
}
