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

// ---------------------------------------------------------------------------
// Mac differential base bookkeeping
// ---------------------------------------------------------------------------

/**
 * What MacUpdater's differential downloader silently assumes: that
 * `{cache}/update.zip` is the zip of the *running* version. It derives the old
 * blockmap URL by substituting `app.getVersion()` into the new artifact's URL
 * and never checks that the file on disk matches. The moment the base is any
 * other version — downloaded but not restarted before the next release, an
 * old pre-warm, a cache cleaner — every block fails the final sha512 check and
 * the update falls back to a full download, quietly, for every release after
 * (the failed download then overwrites update.zip with the new zip, so the
 * base is stale again the next time around). Been saw exactly this: "这几个
 * 版本都在进行全量下载".
 *
 * The sidecar records which version the base really is, so the download can
 * diff against *that* blockmap instead of the one for the running version.
 */
export interface UpdateBaseSidecar {
    version: string;
    arch: string;
    size: number;
}

export const UPDATE_BASE_SIDECAR_NAME = 'update.zip.version';

export function serializeBaseSidecar(sidecar: UpdateBaseSidecar): string {
    return JSON.stringify(sidecar);
}

export function parseBaseSidecar(text: string | null | undefined): UpdateBaseSidecar | null {
    if (!text) return null;
    try {
        const raw = JSON.parse(text) as Partial<UpdateBaseSidecar>;
        if (typeof raw.version !== 'string' || !/^\d+\.\d+\.\d+/.test(raw.version)) return null;
        if (typeof raw.size !== 'number' || !Number.isFinite(raw.size) || raw.size <= 0) return null;
        return { version: raw.version, arch: typeof raw.arch === 'string' ? raw.arch : '', size: raw.size };
    } catch {
        return null;
    }
}

/**
 * Versions whose blockmap is worth fetching to identify an unlabelled base by
 * size: the running version first (the common legacy case: the base is fine,
 * it just predates the sidecar), then the patch releases between the running
 * and the offered version (downloaded-but-not-restarted), then the last
 * `lookBack` patch releases before the running one (an old pre-warm or a base
 * left by a downgrade). Only the patch component is walked — with several
 * releases a day that is where the stale bases are, and each blockmap costs a
 * ~470KB fetch.
 */
export function candidateBaseVersions(appVersion: string, newVersion: string, lookBack = 10): string[] {
    const parse = (v: string): [number, number, number] | null => {
        const m = /^(\d+)\.(\d+)\.(\d+)/.exec(v);
        return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
    };
    const cur = parse(appVersion);
    if (!cur) return [appVersion];
    const out: string[] = [appVersion];
    const next = parse(newVersion);
    if (next && next[0] === cur[0] && next[1] === cur[1]) {
        for (let p = cur[2] + 1; p < next[2]; p++) out.push(`${cur[0]}.${cur[1]}.${p}`);
    }
    for (let p = cur[2] - 1; p >= Math.max(0, cur[2] - lookBack); p--) out.push(`${cur[0]}.${cur[1]}.${p}`);
    return out;
}

/** Total byte length described by an electron-builder v2 blockmap. */
export function blockmapTotalSize(blockmap: unknown): number | null {
    const files = (blockmap as { files?: Array<{ sizes?: number[] }> } | null)?.files;
    if (!Array.isArray(files) || files.length === 0) return null;
    let total = 0;
    for (const file of files) {
        if (!Array.isArray(file.sizes)) return null;
        for (const size of file.sizes) total += size;
    }
    return total;
}

export type DifferentialBasePlan =
    | { kind: 'as-is' } // base matches the running version; electron-updater's default is right
    | { kind: 'override'; baseVersion: string } // base is some other version — diff against that one
    | { kind: 'disable'; reason: string } // no usable base — skip the doomed diff, go straight to full
    | { kind: 'none' }; // no base at all — electron-updater will do a full download anyway

/**
 * Decides how the next download should treat the base on disk.
 * `baseSize` is the size of `update.zip` (undefined when absent).
 */
export function planDifferentialBase(
    appVersion: string,
    arch: string,
    baseSize: number | undefined,
    sidecar: UpdateBaseSidecar | null,
    identifiedVersion: string | null | undefined
): DifferentialBasePlan {
    if (baseSize === undefined || baseSize <= 0) return { kind: 'none' };
    if (sidecar && sidecar.size === baseSize && (!sidecar.arch || sidecar.arch === arch)) {
        return sidecar.version === appVersion ? { kind: 'as-is' } : { kind: 'override', baseVersion: sidecar.version };
    }
    if (identifiedVersion) {
        return identifiedVersion === appVersion ? { kind: 'as-is' } : { kind: 'override', baseVersion: identifiedVersion };
    }
    if (identifiedVersion === null) {
        return {
            kind: 'disable',
            reason: sidecar ? `sidecar says ${sidecar.version}/${sidecar.size} bytes but update.zip is ${baseSize} bytes` : 'base version unknown',
        };
    }
    // identification was not attempted (offline, no url) — leave electron-updater to try
    return { kind: 'as-is' };
}
