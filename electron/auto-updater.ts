import { app, BrowserWindow } from 'electron';
import { existsSync, statSync, createWriteStream, createReadStream, mkdirSync, unlinkSync, renameSync, writeFileSync } from 'fs';
import { join, dirname, basename } from 'path';
import { homedir } from 'os';
import { fileURLToPath } from 'url';
import { createRequire } from 'node:module';
import * as https from 'node:https';
import { createHash } from 'node:crypto';
import type { AppUpdater, UpdateInfo } from 'electron-updater';
import { applyRpmUpdaterPatch } from './rpm-updater-patch';
import { pickRescueArtifact, updaterCacheBaseDir } from './update-artifact';
import type { AppInfo, AutoUpdateStatusPayload, ManualUpdateResult } from '../src/types/auto-update';
import { applyProxyToSession, getNetworkSettings, getProxyNodeAgent, onNetworkSettingsChanged } from './network';

// ESM compatibility shim for __dirname and require
const __filename = fileURLToPath(import.meta.url);
const __dirname = dirname(__filename);
const require = createRequire(import.meta.url);

// In dev mode, use the dev-app-update.yml config file
// __dirname in dev mode points to out/main, so we need to go up two levels
const DEV_UPDATE_CONFIG_PATH = join(__dirname, '..', '..', 'dev-app-update.yml');

const AUTO_UPDATE_LOGGER = {
    log: (message: string) => console.log('[auto-update]', message),
    info: (message: string) => console.info('[auto-update]', message),
    warn: (message: string) => console.warn('[auto-update]', message),
    error: (message: string) => console.error('[auto-update]', message),
};

const SUPPORTED_PLATFORMS = new Set(['darwin', 'win32', 'linux']);
const UNSUPPORTED_MESSAGE = 'Auto-update is only available for distribution builds.';

// Lazy-loaded autoUpdater instance to avoid ENOENT errors in dev mode
let autoUpdater: AppUpdater | null = null;

function getAutoUpdater(): AppUpdater {
    if (!autoUpdater) {
        // Dynamic import to avoid loading electron-updater in dev mode
        const electronUpdater = require('electron-updater');
        autoUpdater = electronUpdater.autoUpdater;
        // electron-updater's RPM path is broken on every non-openSUSE distro
        // (see rpm-updater-patch.ts). Repair it before an install can run.
        applyRpmUpdaterPatch(AUTO_UPDATE_LOGGER);
        // Configure electron-updater logger
        autoUpdater!.logger = {
            info: AUTO_UPDATE_LOGGER.info,
            warn: AUTO_UPDATE_LOGGER.warn,
            error: AUTO_UPDATE_LOGGER.error,
            debug: AUTO_UPDATE_LOGGER.log,
        };

        // In dev mode, use the dev-app-update.yml config file
        if (!app.isPackaged && existsSync(DEV_UPDATE_CONFIG_PATH)) {
            autoUpdater!.updateConfigPath = DEV_UPDATE_CONFIG_PATH;
            autoUpdater!.forceDevUpdateConfig = true;
            AUTO_UPDATE_LOGGER.info(`Using dev update config: ${DEV_UPDATE_CONFIG_PATH}`);
        }
    }
    return autoUpdater!;
}

let autoUpdaterInitialized = false;
let manualCheckInProgress = false;
let lastStatus: AutoUpdateStatusPayload | null = null;
let lastUpdateInfo: UpdateInfo | null = null;
// Captured from UpdateInfo.files[0].size on `update-available`. The full
// package size — what we'd transfer in a fresh download.
let cachedTotalSize: number | undefined;
// Flips true once a `download-progress` event reports a `total` meaningfully
// smaller than `cachedTotalSize` — that's how we detect electron-updater's
// differential downloader kicked in.
let cachedIncremental = false;
// Threshold below which a delta is "meaningfully" smaller than full. Anything
// above this is treated as a full download (or a near-rewrite where the diff
// wouldn't save much anyway).
const INCREMENTAL_RATIO_THRESHOLD = 0.9;

function getInitialStatus(): AutoUpdateStatusPayload {
    if (lastStatus === null) {
        lastStatus = isAutoUpdateSupported() ? { status: 'idle' } : { status: 'unsupported', detail: UNSUPPORTED_MESSAGE };
    }
    return lastStatus;
}

function broadcastStatus(payload: AutoUpdateStatusPayload) {
    lastStatus = payload;
    BrowserWindow.getAllWindows().forEach(window => {
        if (!window.isDestroyed()) {
            window.webContents.send('auto-update-status', payload);
        }
    });
}

function registerAutoUpdaterListeners() {
    const updater = getAutoUpdater();

    updater.on('checking-for-update', () => {
        AUTO_UPDATE_LOGGER.info('Checking for updates...');
        broadcastStatus({ status: 'checking', triggeredByUser: manualCheckInProgress });
    });

    updater.on('update-available', info => {
        AUTO_UPDATE_LOGGER.info(`Update available: ${info.version}`);
        lastUpdateInfo = info;
        cachedTotalSize = info.files?.[0]?.size;
        cachedIncremental = false;
        broadcastStatus({
            status: 'update-available',
            version: info.version,
            triggeredByUser: manualCheckInProgress,
            totalSize: cachedTotalSize,
            incremental: false,
        });
    });

    updater.on('update-not-available', info => {
        AUTO_UPDATE_LOGGER.info(`No update available. Current version: ${info.version}`);
        broadcastStatus({ status: 'update-not-available', triggeredByUser: manualCheckInProgress });
    });

    updater.on('download-progress', progress => {
        AUTO_UPDATE_LOGGER.info(
            `Download progress: ${progress.percent.toFixed(2)}% (${progress.transferred}/${progress.total}) @ ${progress.bytesPerSecond} B/s`
        );
        // Detect differential: when electron-updater's diff downloader is
        // active, `progress.total` is the sum of bytes that actually need to
        // transfer (changed blocks), which is much smaller than the full
        // package. Latch the flag so the dialog can show an "Incremental"
        // indicator and use the real (smaller) total throughout the download.
        if (cachedTotalSize !== undefined && progress.total > 0) {
            const looksDifferential = progress.total < cachedTotalSize * INCREMENTAL_RATIO_THRESHOLD;
            if (looksDifferential && !cachedIncremental) {
                cachedIncremental = true;
                AUTO_UPDATE_LOGGER.info(`Differential download detected: ${progress.total} bytes to transfer vs ${cachedTotalSize} full package`);
            } else if (!looksDifferential && cachedIncremental) {
                // electron-updater gave up on the diff (bad old blockmap, a
                // sha512 mismatch at the end of the patched file, a dropped
                // range request) and restarted as a full download. Un-latch,
                // or the dialog keeps claiming "Incremental" while the bar
                // resets to 0% against a total that just grew by an order of
                // magnitude — which reads as "it's downloading forever".
                cachedIncremental = false;
                AUTO_UPDATE_LOGGER.warn(`Differential download fell back to a full download (${progress.total} bytes)`);
            }
        }
        // Surface the real per-event total — for differential this is the
        // delta size, for full it's the package size. The progress bar should
        // reflect actual work, not the full package.
        const total = progress.total > 0 ? progress.total : cachedTotalSize;
        broadcastStatus({
            status: 'downloading',
            percent: progress.percent,
            transferred: progress.transferred,
            total,
            bytesPerSecond: progress.bytesPerSecond,
            totalSize: cachedTotalSize,
            incremental: cachedIncremental,
            triggeredByUser: manualCheckInProgress,
        });
    });

    updater.on('update-downloaded', info => {
        AUTO_UPDATE_LOGGER.info(`Update downloaded: ${info.version}`);
        lastUpdateInfo = info;
        broadcastStatus({
            status: 'update-downloaded',
            version: info.version,
            triggeredByUser: manualCheckInProgress,
            totalSize: cachedTotalSize,
            incremental: cachedIncremental,
        });
        // Note: We no longer show a dialog here - the frontend handles the restart confirmation
    });

    updater.on('error', error => {
        AUTO_UPDATE_LOGGER.error(`Update error: ${error.message}`);
        broadcastStatus({ status: 'error', detail: error.message, triggeredByUser: manualCheckInProgress });
    });
}

/**
 * electron-updater performs update checks and downloads through its own
 * session partition ("electron-updater") via Electron's net module — none of
 * that traffic passes through networkFetch or the global undici dispatcher,
 * so it would bypass the configured proxy entirely without this.
 */
async function applyProxyToUpdaterSession(updater: AppUpdater): Promise<void> {
    try {
        await applyProxyToSession(updater.netSession);
    } catch (error) {
        AUTO_UPDATE_LOGGER.warn(`Failed to apply proxy to updater session: ${error instanceof Error ? error.message : String(error)}`);
    }
}

function hasUpdateConfig(): boolean {
    if (app.isPackaged) {
        // Check if app-update.yml exists in the resources directory
        const updateConfigPath = join(process.resourcesPath, 'app-update.yml');
        return existsSync(updateConfigPath);
    }
    // In dev mode, check if dev-app-update.yml exists
    return existsSync(DEV_UPDATE_CONFIG_PATH);
}

export function isAutoUpdateSupported() {
    return SUPPORTED_PLATFORMS.has(process.platform) && hasUpdateConfig();
}

export function getLastAutoUpdateStatus(): AutoUpdateStatusPayload {
    return getInitialStatus();
}

export function getAppInfo(): AppInfo {
    return {
        name: app.getName(),
        version: app.getVersion(),
        autoUpdateSupported: isAutoUpdateSupported(),
        autoUpdateStatus: getLastAutoUpdateStatus(),
    };
}

export function initializeAutoUpdater() {
    if (!isAutoUpdateSupported()) {
        AUTO_UPDATE_LOGGER.info('Skipping auto-update initialization: ' + UNSUPPORTED_MESSAGE);
        return;
    }

    if (autoUpdaterInitialized) {
        return;
    }

    const updater = getAutoUpdater();

    // Configure auto-updater
    // Disable auto-download - user will trigger download manually via UpdaterDialog
    updater.autoDownload = false;
    updater.autoInstallOnAppQuit = true;

    // Route updater traffic through the configured network proxy, and keep the
    // session in sync when proxy settings change at runtime.
    void applyProxyToUpdaterSession(updater);
    onNetworkSettingsChanged(() => {
        void applyProxyToUpdaterSession(updater);
    });

    // Supply credentials when an authenticating proxy challenges the updater.
    updater.on('login', (authInfo, callback) => {
        const proxy = getNetworkSettings().proxy;
        if (authInfo.isProxy && proxy.enabled && proxy.username) {
            callback(proxy.username, proxy.password || '');
        } else {
            // Empty credentials cancel the auth challenge (same as not answering)
            callback('', '');
        }
    });

    registerAutoUpdaterListeners();

    // Check for updates on startup (after 3 seconds)
    setTimeout(() => {
        updater.checkForUpdates().catch(error => {
            AUTO_UPDATE_LOGGER.error(`Failed to check for updates: ${error.message}`);
        });
    }, 3000);

    // Check for updates every 30 minutes
    setInterval(
        () => {
            updater.checkForUpdates().catch(error => {
                AUTO_UPDATE_LOGGER.error(`Failed to check for updates: ${error.message}`);
            });
        },
        30 * 60 * 1000
    );

    // Pre-warm the update.zip cache so the user's *first* in-app update can be
    // differential. electron-updater's Mac diff downloader requires the prior
    // version's full zip at `~/Library/Caches/{appName}-updater/update.zip` to
    // compute the byte-block diff against the new zip. Without pre-warming,
    // users freshly installed via DMG always pay the full-download cost on
    // their first update; cache is then populated as a side effect of that
    // full download, and only update #2 onwards is differential. Pre-warming
    // closes that gap by background-fetching the currently-running version's
    // zip on first launch.
    setTimeout(() => {
        prewarmUpdateCache().catch(error => {
            AUTO_UPDATE_LOGGER.warn(`Update cache pre-warm failed: ${error?.message ?? error}`);
        });
    }, 60_000);

    autoUpdaterInitialized = true;
}

// ---------------------------------------------------------------------------
// Updater cache location + pre-warming (Mac differential bootstrap)
// ---------------------------------------------------------------------------

function getUpdaterCacheDir(): string {
    // `{updaterCacheBaseDir()}/{updaterCacheDirName}` — see update-artifact.ts
    // for why this is not app.getPath('userData').
    // Prefer the exact dir name from app-update.yml (electron-builder writes
    // the lowercased package name there); the app.getName() fallback only
    // matches on case-insensitive filesystems.
    let dirName = `${app.getName()}-updater`;
    try {
        const yamlPath = app.isPackaged ? join(process.resourcesPath, 'app-update.yml') : DEV_UPDATE_CONFIG_PATH;
        if (existsSync(yamlPath)) {
            const text = require('fs').readFileSync(yamlPath, 'utf-8');
            const match = text.match(/^\s*updaterCacheDirName:\s*(\S+)/m);
            if (match?.[1]) dirName = match[1];
        }
    } catch {
        /* fall back to app name */
    }
    return join(updaterCacheBaseDir(process.platform, process.env, homedir(), join), dirName);
}

function getMacUpdateZipCachePath(): string {
    // The diff base is always `update.zip` within the updater cache dir
    // (see MacUpdater.CURRENT_MAC_APP_ZIP_FILE_NAME).
    return join(getUpdaterCacheDir(), 'update.zip');
}

function getUpdatesBaseUrl(): string | undefined {
    // Read from app-update.yml in the packaged resources. Fallback: hardcoded
    // alma URL. We avoid hardcoding so a fork can override via electron-builder.
    try {
        const yamlPath = app.isPackaged ? join(process.resourcesPath, 'app-update.yml') : DEV_UPDATE_CONFIG_PATH;
        if (!existsSync(yamlPath)) return undefined;
        const text = require('fs').readFileSync(yamlPath, 'utf-8');
        const match = text.match(/^\s*url:\s*(\S+)/m);
        return match?.[1]?.replace(/\/?$/, '/');
    } catch {
        return undefined;
    }
}

// One HTTP attempt of a resumable download: appends to `partPath` from `offset`
// via a Range request (or restarts from zero when the server ignores Range).
// Resolves with the total file size when the server reports one.
function downloadAttempt(
    url: string,
    partPath: string,
    offset: number,
    onProgress?: (transferred: number, total?: number) => void,
    redirectsLeft = 5
): Promise<number | undefined> {
    return new Promise((resolve, reject) => {
        const headers: Record<string, string> = offset > 0 ? { Range: `bytes=${offset}-` } : {};
        // Honor the configured proxy — this is a bare node:https request that
        // neither the global fetch dispatcher nor any Electron session covers.
        const req = https.get(url, { agent: getProxyNodeAgent(), headers }, response => {
            const status = response.statusCode ?? 0;
            if ((status === 301 || status === 302 || status === 307 || status === 308) && response.headers.location) {
                response.resume();
                if (redirectsLeft <= 0) {
                    reject(new Error(`Too many redirects fetching ${url}`));
                    return;
                }
                downloadAttempt(response.headers.location, partPath, offset, onProgress, redirectsLeft - 1).then(resolve, reject);
                return;
            }
            if (status === 416) {
                // Requested range beyond EOF — the part file already covers the
                // whole object. Let the caller verify its size.
                response.resume();
                resolve(undefined);
                return;
            }
            if (status !== 200 && status !== 206) {
                response.resume();
                reject(new Error(`HTTP ${status} fetching ${url}`));
                return;
            }
            const append = status === 206 && offset > 0;
            let total: number | undefined;
            if (status === 206) {
                const match = /\/(\d+)\s*$/.exec(String(response.headers['content-range'] ?? ''));
                if (match) total = Number(match[1]);
            } else {
                const len = Number(response.headers['content-length'] ?? 0);
                if (len > 0) total = len;
            }
            const file = createWriteStream(partPath, { flags: append ? 'a' : 'w' });
            let transferred = append ? offset : 0;
            let settled = false;
            const fail = (err: Error) => {
                if (settled) return;
                settled = true;
                file.close(() => reject(err));
            };
            response.on('data', (chunk: Buffer) => {
                transferred += chunk.length;
                onProgress?.(transferred, total);
            });
            response.pipe(file);
            file.on('finish', () => {
                file.close(err => (err ? fail(err) : ((settled = true), resolve(total))));
            });
            response.on('error', fail);
            file.on('error', fail);
        });
        req.on('error', reject);
        // Idle timeout (socket inactivity), NOT a total-duration cap — a slow
        // proxy must be allowed to take as long as it needs while progressing.
        req.setTimeout(90_000, () => {
            req.destroy(new Error(`Idle timeout fetching ${url}`));
        });
    });
}

function partFileSize(path: string): number {
    try {
        return statSync(path).size;
    } catch {
        return 0;
    }
}

/**
 * Resumable download with breakpoint-resume (断点续传): progress persists in a
 * `.part` file that survives retries AND app restarts. Only consecutive
 * attempts that make no progress count against the retry budget, so a flaky
 * proxy that keeps dropping mid-stream can still finish a large file.
 */
async function resumableDownload(
    url: string,
    dest: string,
    opts: { expectedSize?: number; onProgress?: (transferred: number, total?: number) => void; maxStalledAttempts?: number } = {}
): Promise<void> {
    const partPath = `${dest}.part`;
    const maxStalled = opts.maxStalledAttempts ?? 6;
    let stalled = 0;
    for (;;) {
        const before = partFileSize(partPath);
        try {
            const reportedTotal = await downloadAttempt(url, partPath, before, opts.onProgress);
            const size = partFileSize(partPath);
            const expected = opts.expectedSize ?? reportedTotal;
            if (expected !== undefined && size !== expected) {
                if (size > expected) {
                    // Corrupt/oversized part (e.g. feed changed mid-download) — start over.
                    try {
                        unlinkSync(partPath);
                    } catch {
                        /* ignore */
                    }
                    throw new Error(`Part file larger than expected (${size} > ${expected}), restarting`);
                }
                throw new Error(`Incomplete download: ${size}/${expected} bytes`);
            }
            renameSync(partPath, dest);
            return;
        } catch (err) {
            const after = partFileSize(partPath);
            if (after > before) {
                stalled = 0; // made progress — reset the budget
            } else {
                stalled++;
            }
            if (stalled >= maxStalled) throw err;
            const backoffMs = Math.min(1000 * 2 ** stalled, 30_000);
            AUTO_UPDATE_LOGGER.warn(`Download interrupted at ${after} bytes (${err instanceof Error ? err.message : String(err)}); resuming in ${backoffMs}ms`);
            await new Promise(r => setTimeout(r, backoffMs));
        }
    }
}

async function prewarmUpdateCache(): Promise<void> {
    // Mac is the only platform where electron-updater needs an out-of-band
    // cache to enable differential downloads. Windows NSIS embeds the
    // blockmap in the installer itself; AppImage similarly. So scope to Mac.
    if (process.platform !== 'darwin') return;
    if (!app.isPackaged) return;
    if (!isAutoUpdateSupported()) return;

    const cachePath = getMacUpdateZipCachePath();
    if (existsSync(cachePath)) {
        try {
            const stats = statSync(cachePath);
            if (stats.size > 0) {
                AUTO_UPDATE_LOGGER.info(`Update cache already populated (${stats.size} bytes); skipping pre-warm`);
                return;
            }
        } catch {
            /* fall through and re-fetch */
        }
    }

    const baseUrl = getUpdatesBaseUrl();
    if (!baseUrl) {
        AUTO_UPDATE_LOGGER.warn('Cannot pre-warm update cache: no update url configured');
        return;
    }
    const version = app.getVersion();
    const arch = process.arch === 'arm64' ? 'arm64' : 'x64';
    const zipName = `${app.getName().toLowerCase()}-${version}-mac-${arch}.zip`;
    const url = new URL(zipName, baseUrl).toString();

    AUTO_UPDATE_LOGGER.info(`Pre-warming update cache from ${url}`);
    try {
        mkdirSync(dirname(cachePath), { recursive: true });
        // Resumable: interrupted pre-warms (proxy drops, app quits) leave a
        // .part file and continue from where they stopped next time.
        await resumableDownload(url, cachePath);
        const finalSize = statSync(cachePath).size;
        AUTO_UPDATE_LOGGER.info(`Update cache pre-warmed (${finalSize} bytes) — next update will be differential`);
    } catch (error) {
        const message = error instanceof Error ? error.message : String(error);
        AUTO_UPDATE_LOGGER.warn(`Update cache pre-warm aborted: ${message}`);
    }
}

export async function checkForUpdatesManually(): Promise<ManualUpdateResult> {
    if (!isAutoUpdateSupported()) {
        return { status: 'unsupported', message: UNSUPPORTED_MESSAGE };
    }

    if (!autoUpdaterInitialized) {
        return { status: 'error', message: 'Auto updater is not initialized yet.' };
    }

    if (manualCheckInProgress) {
        return { status: 'error', message: 'Update check is already running.' };
    }

    manualCheckInProgress = true;

    const updater = getAutoUpdater();

    return new Promise(resolve => {
        const cleanup = () => {
            manualCheckInProgress = false;
            updater.removeListener('update-available', onAvailable);
            updater.removeListener('update-not-available', onNotAvailable);
            updater.removeListener('update-downloaded', onDownloaded);
            updater.removeListener('error', onError);
        };

        const onAvailable = (info: { version: string }) => {
            cleanup();
            resolve({ status: 'update-available', version: info.version });
        };

        const onNotAvailable = () => {
            cleanup();
            resolve({ status: 'update-not-available' });
        };

        const onDownloaded = (info: { version: string }) => {
            cleanup();
            resolve({ status: 'update-downloaded', version: info.version });
        };

        const onError = (error: Error) => {
            cleanup();
            resolve({ status: 'error', message: error.message });
        };

        updater.once('update-available', onAvailable);
        updater.once('update-not-available', onNotAvailable);
        updater.once('update-downloaded', onDownloaded);
        updater.once('error', onError);

        updater.checkForUpdates().catch(onError);
    });
}

export function quitAndInstall() {
    getAutoUpdater().quitAndInstall(false, true);
}

export interface UpdateInfoPayload {
    version: string;
    releaseNotes: string | null;
    releaseDate: string;
}

export function getUpdateInfo(): UpdateInfoPayload | null {
    if (!lastUpdateInfo) {
        return null;
    }

    let releaseNotes: string | null = null;
    if (lastUpdateInfo.releaseNotes) {
        if (typeof lastUpdateInfo.releaseNotes === 'string') {
            releaseNotes = lastUpdateInfo.releaseNotes;
        } else if (Array.isArray(lastUpdateInfo.releaseNotes)) {
            // Handle array of release notes (for multi-version updates)
            releaseNotes = lastUpdateInfo.releaseNotes.map(note => (typeof note === 'string' ? note : note.note)).join('\n\n');
        }
    }

    return {
        version: lastUpdateInfo.version,
        releaseNotes,
        releaseDate: lastUpdateInfo.releaseDate,
    };
}

function hashFileSha512Base64(filePath: string): Promise<string> {
    return new Promise((resolve, reject) => {
        const hash = createHash('sha512');
        const stream = createReadStream(filePath);
        stream.on('data', chunk => hash.update(chunk));
        stream.on('end', () => resolve(hash.digest('base64')));
        stream.on('error', reject);
    });
}

/**
 * Rescue path when electron-updater's own download fails on an unstable
 * connection (issue alma-releases#35 item 9): download the full update
 * artifact ourselves with breakpoint-resume into electron-updater's pending
 * cache (`{cacheDir}/pending/` + `update-info.json`), then re-run
 * downloadUpdate() — its DownloadedUpdateHelper validates the cached file's
 * sha512 and skips the network entirely. The .part file survives app
 * restarts, so even a repeatedly-dropped download eventually completes.
 *
 * This is not a Mac luxury. electron-updater's own downloader restarts from
 * byte 0 on every dropped connection, and the Windows installer is ~900MB
 * since LibreOffice was bundled in v0.4.32 — on a link that drops even once
 * per 900MB, a plain download provably never finishes ("无尽下载").
 */
async function rescueDownloadWithResume(): Promise<boolean> {
    if (!app.isPackaged) return false;
    if (process.platform !== 'darwin' && process.platform !== 'win32') return false;
    const info = lastUpdateInfo;
    if (!info?.files?.length) return false;
    const baseUrl = getUpdatesBaseUrl();
    if (!baseUrl) return false;

    try {
        const fileEntry = pickRescueArtifact(process.platform, process.arch === 'arm64' ? 'arm64' : 'x64', info.files);
        if (!fileEntry?.sha512) return false;

        const fileName = decodeURIComponent(basename(fileEntry.url));
        const url = new URL(fileEntry.url, baseUrl).toString();
        const cacheDir = getUpdaterCacheDir();
        const stagingDir = join(cacheDir, 'resume-staging');
        mkdirSync(stagingDir, { recursive: true });
        const stagedPath = join(stagingDir, fileName);

        AUTO_UPDATE_LOGGER.info(`Resumable rescue: downloading ${url}`);
        let lastBroadcastAt = 0;
        let lastSample: { at: number; bytes: number } | null = null;
        await resumableDownload(url, stagedPath, {
            expectedSize: fileEntry.size,
            onProgress: (transferred, total) => {
                const now = Date.now();
                if (now - lastBroadcastAt < 500) return;
                const bytesPerSecond = lastSample && now > lastSample.at ? Math.max(0, ((transferred - lastSample.bytes) / (now - lastSample.at)) * 1000) : 0;
                lastBroadcastAt = now;
                lastSample = { at: now, bytes: transferred };
                const effectiveTotal = total ?? fileEntry.size ?? cachedTotalSize;
                broadcastStatus({
                    status: 'downloading',
                    percent: effectiveTotal ? (transferred / effectiveTotal) * 100 : 0,
                    transferred,
                    total: effectiveTotal,
                    bytesPerSecond,
                    totalSize: cachedTotalSize,
                    incremental: false,
                    triggeredByUser: false,
                });
            },
        });

        // Integrity check against the feed's sha512 before handing the file
        // to electron-updater (which will verify it again).
        const sha512 = await hashFileSha512Base64(stagedPath);
        if (sha512 !== fileEntry.sha512) {
            AUTO_UPDATE_LOGGER.warn(`Resumable rescue: checksum mismatch (got ${sha512.substring(0, 12)}…), discarding`);
            try {
                unlinkSync(stagedPath);
            } catch {
                /* ignore */
            }
            return false;
        }

        const pendingDir = join(cacheDir, 'pending');
        mkdirSync(pendingDir, { recursive: true });
        renameSync(stagedPath, join(pendingDir, fileName));
        writeFileSync(join(pendingDir, 'update-info.json'), JSON.stringify({ fileName, sha512 }));
        AUTO_UPDATE_LOGGER.info(`Resumable rescue: ${fileName} staged into pending cache, re-running downloadUpdate`);

        // Validates the cached file (sha512) and completes without network
        // (executeDownload -> validateDownloadedPath -> getValidCachedUpdateFile).
        await getAutoUpdater().downloadUpdate();
        return true;
    } catch (error) {
        AUTO_UPDATE_LOGGER.warn(`Resumable rescue failed: ${error instanceof Error ? error.message : String(error)}`);
        return false;
    }
}

export async function downloadUpdate(): Promise<{ success: boolean; error?: string }> {
    if (!isAutoUpdateSupported()) {
        return { success: false, error: UNSUPPORTED_MESSAGE };
    }

    if (!autoUpdaterInitialized) {
        return { success: false, error: 'Auto updater is not initialized yet.' };
    }

    try {
        const updater = getAutoUpdater();
        await updater.downloadUpdate();
        return { success: true };
    } catch (error) {
        const message = error instanceof Error ? error.message : 'Unknown error';

        // If sha512 checksum mismatch, clear cache and retry once
        if (message.includes('sha512 checksum mismatch') || message.includes('checksum')) {
            AUTO_UPDATE_LOGGER.warn('Checksum mismatch detected, clearing update cache and retrying...');
            try {
                const { rmSync } = await import('fs');
                // Must be the updater's cache dir, not userData: on Windows
                // that is %LOCALAPPDATA%\{updaterCacheDirName}\pending, so
                // clearing userData/pending left the bad file in place and the
                // retry re-downloaded the full installer only to fail again.
                const cachePath = join(getUpdaterCacheDir(), 'pending');
                rmSync(cachePath, { recursive: true, force: true });
                AUTO_UPDATE_LOGGER.info('Cleared update cache, retrying download...');
                const updater2 = getAutoUpdater();
                await updater2.checkForUpdates();
                await updater2.downloadUpdate();
                return { success: true };
            } catch (retryError) {
                const retryMessage = retryError instanceof Error ? retryError.message : 'Unknown retry error';
                AUTO_UPDATE_LOGGER.error(`Retry after cache clear also failed: ${retryMessage}`);
                return { success: false, error: `Checksum mismatch persists after cache clear: ${retryMessage}` };
            }
        }

        // Transient network failure (proxy drop, reset connection): try the
        // resumable rescue — full zip with Range-resume into the pending cache.
        AUTO_UPDATE_LOGGER.warn(`electron-updater download failed (${message}); attempting resumable rescue`);
        if (await rescueDownloadWithResume()) {
            return { success: true };
        }

        AUTO_UPDATE_LOGGER.error(`Failed to download update: ${message}`);
        return { success: false, error: message };
    }
}
