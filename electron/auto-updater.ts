import { app, BrowserWindow, dialog, Notification } from 'electron';
import { noteQuitReason } from './lifecycleLog';
import { existsSync, statSync, createReadStream, mkdirSync, unlinkSync, renameSync, writeFileSync, appendFileSync } from 'fs';
import { join, dirname, basename } from 'path';
import { homedir } from 'os';
import { fileURLToPath } from 'url';
import { createRequire } from 'node:module';
import { createHash } from 'node:crypto';
import type { AppUpdater, UpdateInfo } from 'electron-updater';
import { applyRpmUpdaterPatch } from './rpm-updater-patch';
import { applyUpdaterIdleTimeoutPatch } from './updater-idle-timeout-patch';
import { pickRescueArtifact, updaterCacheBaseDir, type UpdateBaseSidecar } from './update-artifact';
import { DifferentialBaseKeeper } from './update-differential-base';
import { resumableDownload } from './resumable-download';
import type { AppInfo, AutoUpdateStatusPayload, ManualUpdateResult } from '../src/types/auto-update';
import { applyProxyToSession, getNetworkSettings, getProxyNodeAgent, networkFetch, onNetworkSettingsChanged } from './network';
import { databaseService } from './database-sqlite';

// ESM compatibility shim for __dirname and require
const __filename = fileURLToPath(import.meta.url);
const __dirname = dirname(__filename);
const require = createRequire(import.meta.url);

// In dev mode, use the dev-app-update.yml config file
// __dirname in dev mode points to out/main, so we need to go up two levels
const DEV_UPDATE_CONFIG_PATH = join(__dirname, '..', '..', 'dev-app-update.yml');

// The packaged app keeps no console, so until now a user reporting "it keeps
// downloading the whole thing" could only send a screenshot — electron-
// updater's "Cannot download differentially, fallback to full download" and
// its reason were gone with the process. Mirror every line into
// `{userData}/auto-update.log` (~2MB, one rotation) so the next report can
// come with the actual decision trail.
const AUTO_UPDATE_LOG_MAX_BYTES = 2 * 1024 * 1024;
let autoUpdateLogPath: string | null | undefined;

function appendAutoUpdateLog(level: string, message: string) {
    try {
        if (autoUpdateLogPath === undefined) {
            autoUpdateLogPath = join(app.getPath('userData'), 'auto-update.log');
        }
        if (!autoUpdateLogPath) return;
        try {
            if (statSync(autoUpdateLogPath).size > AUTO_UPDATE_LOG_MAX_BYTES) {
                renameSync(autoUpdateLogPath, `${autoUpdateLogPath}.1`);
            }
        } catch {
            /* no file yet */
        }
        appendFileSync(autoUpdateLogPath, `${new Date().toISOString()} ${level} ${message}\n`);
    } catch {
        autoUpdateLogPath = null; // unwritable userData: stay console-only, don't retry per line
    }
}

// electron-updater's debug channel prints one line per blockmap entry it
// finds twice (2,000+ in one burst) and one per range request (about five a
// second for a whole differential download). Each became a synchronous
// append on the main process. Keep them out of the file and leave a count.
let droppedDebugLines = 0;
function isNoisyUpdaterDebugLine(message: string): boolean {
    return message.includes('duplicated in blockmap') || message.startsWith('download range:');
}

const AUTO_UPDATE_LOGGER = {
    log: (message: string) => {
        if (isNoisyUpdaterDebugLine(message)) {
            droppedDebugLines += 1;
            return;
        }
        if (droppedDebugLines > 0) {
            appendAutoUpdateLog('D', `(${droppedDebugLines} blockmap/range debug lines omitted)`);
            droppedDebugLines = 0;
        }
        console.log('[auto-update]', message);
        appendAutoUpdateLog('D', message);
    },
    info: (message: string) => {
        console.info('[auto-update]', message);
        appendAutoUpdateLog('I', message);
    },
    warn: (message: string) => {
        console.warn('[auto-update]', message);
        appendAutoUpdateLog('W', message);
    },
    error: (message: string) => {
        console.error('[auto-update]', message);
        appendAutoUpdateLog('E', message);
    },
};

export function getAutoUpdateLogPath(): string {
    return join(app.getPath('userData'), 'auto-update.log');
}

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
        // Electron's net requests never emit `socket`, so upstream's request
        // timeout never arms and a stalled range request hangs the download
        // forever (see updater-idle-timeout-patch.ts).
        applyUpdaterIdleTimeoutPatch(AUTO_UPDATE_LOGGER);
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
// When the last check reached a result. Lives here, not in the About page,
// because that page is mounted only while open — a check that finished at
// startup would otherwise read as "Never" next to "up to date".
let lastCheckedAt: number | undefined;
const CHECK_RESULT_STATUSES = new Set<AutoUpdateStatusPayload['status']>(['update-available', 'update-not-available', 'update-downloaded', 'error']);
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
// True while our downloadUpdate() runs; the pre-warm must not race it for
// `update.zip`.
let downloadInFlight = false;
// Version whose package is already downloaded and waiting for a restart. The
// 30-minute checks keep finding that same version; without this they reported
// 'checking' then 'update-available', so the "restart to update" state turned
// back into a download button.
let downloadedVersion: string | null = null;
// Set while a download was started by the auto-download setting, so its end
// can leave a "ready to restart" notification.
let backgroundDownload = false;
// Set once "restart to update" has been asked for. On macOS, while Squirrel is
// still staging the update, electron-updater's quitAndInstall() only queues a
// listener and returns — the button looks dead, people click again, and every
// click queued another relaunch: two Almas came back (Discord: fishshadow).
// Cleared on an updater error so a failed install can be retried.
let installRequested = false;

function getInitialStatus(): AutoUpdateStatusPayload {
    if (lastStatus === null) {
        lastStatus = isAutoUpdateSupported() ? { status: 'idle' } : { status: 'unsupported', detail: UNSUPPORTED_MESSAGE };
    }
    return lastStatus;
}

function broadcastStatus(payload: AutoUpdateStatusPayload) {
    if (CHECK_RESULT_STATUSES.has(payload.status)) {
        lastCheckedAt = Date.now();
    }
    const stamped: AutoUpdateStatusPayload = lastCheckedAt ? { ...payload, checkedAt: lastCheckedAt } : payload;
    lastStatus = stamped;
    BrowserWindow.getAllWindows().forEach(window => {
        if (!window.isDestroyed()) {
            window.webContents.send('auto-update-status', stamped);
        }
    });
}

function registerAutoUpdaterListeners() {
    const updater = getAutoUpdater();

    updater.on('checking-for-update', () => {
        AUTO_UPDATE_LOGGER.info('Checking for updates...');
        // Keep showing "restart to update" through background re-checks.
        if (downloadedVersion && !manualCheckInProgress) return;
        broadcastStatus({ status: 'checking', triggeredByUser: manualCheckInProgress });
    });

    updater.on('update-available', info => {
        AUTO_UPDATE_LOGGER.info(`Update available: ${info.version}`);
        if (downloadedVersion === info.version) {
            // Already downloaded: re-announce that, not a fresh download offer.
            broadcastStatus({
                status: 'update-downloaded',
                version: info.version,
                triggeredByUser: manualCheckInProgress,
                totalSize: cachedTotalSize,
                incremental: cachedIncremental,
            });
            return;
        }
        downloadedVersion = null;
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
        if (isAutoDownloadEnabled()) {
            AUTO_UPDATE_LOGGER.info(`Auto-download is on; downloading ${info.version} in the background`);
            startBackgroundDownload();
        }
    });

    updater.on('update-not-available', info => {
        AUTO_UPDATE_LOGGER.info(`No update available. Current version: ${info.version}`);
        broadcastStatus({ status: 'update-not-available', triggeredByUser: manualCheckInProgress });
    });

    let lastProgressLogAt = 0;
    updater.on('download-progress', progress => {
        // Fires several times a second; one line every 10s is enough trail.
        const now = Date.now();
        if (now - lastProgressLogAt >= 10_000 || progress.percent >= 100) {
            lastProgressLogAt = now;
            AUTO_UPDATE_LOGGER.info(
                `Download progress: ${progress.percent.toFixed(2)}% (${progress.transferred}/${progress.total}) @ ${progress.bytesPerSecond} B/s`
            );
        }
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
        downloadedVersion = info.version;
        // MacUpdater has just copied the new zip over `update.zip`; label it,
        // or the next download diffs it against the wrong blockmap.
        recordDownloadedBase(info);
        broadcastStatus({
            status: 'update-downloaded',
            version: info.version,
            triggeredByUser: manualCheckInProgress,
            totalSize: cachedTotalSize,
            incremental: cachedIncremental,
        });
        // Note: We no longer show a dialog here - the frontend handles the restart confirmation
        if (backgroundDownload) announceReadyToRestart(info.version);
    });

    updater.on('error', error => {
        installRequested = false;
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

    // First check 15 s after launch, off the startup critical path (the first
    // screen and the post-listen startup steps run in the first seconds). The
    // check itself is async network IO with an idle timeout
    // (updater-idle-timeout-patch.ts), so a slow network never blocks main.
    setTimeout(() => {
        updater.checkForUpdates().catch(error => {
            AUTO_UPDATE_LOGGER.error(`Failed to check for updates: ${error.message}`);
        });
    }, 15_000);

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

async function prewarmUpdateCache(): Promise<void> {
    // Mac is the only platform where electron-updater needs an out-of-band
    // cache to enable differential downloads. Windows NSIS embeds the
    // blockmap in the installer itself; AppImage similarly. So scope to Mac.
    if (process.platform !== 'darwin') return;
    if (!app.isPackaged) return;
    if (!isAutoUpdateSupported()) return;

    if (downloadInFlight) {
        AUTO_UPDATE_LOGGER.info('Update download in progress; skipping pre-warm');
        return;
    }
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
    const arch = currentArch();
    const zipName = `${app.getName().toLowerCase()}-${version}-mac-${arch}.zip`;
    const url = new URL(zipName, baseUrl).toString();

    AUTO_UPDATE_LOGGER.info(`Pre-warming update cache from ${url}`);
    try {
        mkdirSync(dirname(cachePath), { recursive: true });
        // Resumable: interrupted pre-warms (proxy drops, app quits) leave a
        // .part file and continue from where they stopped next time. Land in
        // a staging file first: a pre-warm that started before an update
        // download finished must not overwrite the newer base that download
        // just installed (the old rename-over-cachePath did exactly that).
        const stagingPath = `${cachePath}.prewarm`;
        await resumableDownload(url, stagingPath, { agent: getProxyNodeAgent, onWarn: message => AUTO_UPDATE_LOGGER.warn(message) });
        const finalSize = statSync(stagingPath).size;
        if (downloadInFlight || (existsSync(cachePath) && statSync(cachePath).size > 0)) {
            AUTO_UPDATE_LOGGER.info('A newer base landed while pre-warming; discarding the pre-warm download');
            unlinkSync(stagingPath);
            return;
        }
        renameSync(stagingPath, cachePath);
        writeBaseSidecar({ version, arch, size: finalSize });
        AUTO_UPDATE_LOGGER.info(`Update cache pre-warmed (${finalSize} bytes, v${version}) — next update will be differential`);
    } catch (error) {
        const message = error instanceof Error ? error.message : String(error);
        AUTO_UPDATE_LOGGER.warn(`Update cache pre-warm aborted: ${message}`);
    }
}

// ---------------------------------------------------------------------------
// Which version is update.zip, really? (see update-differential-base.ts)
// ---------------------------------------------------------------------------

function currentArch(): 'arm64' | 'x64' {
    return process.arch === 'arm64' ? 'arm64' : 'x64';
}

let differentialBaseKeeper: DifferentialBaseKeeper | null = null;

function getDifferentialBaseKeeper(): DifferentialBaseKeeper | null {
    if (process.platform !== 'darwin' || !app.isPackaged) return null;
    if (!differentialBaseKeeper) {
        differentialBaseKeeper = new DifferentialBaseKeeper({
            cacheDir: getUpdaterCacheDir(),
            artifactName: app.getName().toLowerCase(),
            appVersion: app.getVersion(),
            arch: currentArch(),
            baseUrl: getUpdatesBaseUrl(),
            fetch: networkFetch,
            log: AUTO_UPDATE_LOGGER,
        });
    }
    return differentialBaseKeeper;
}

function recordDownloadedBase(info: UpdateInfo) {
    getDifferentialBaseKeeper()?.recordDownloadedBase(info);
}

function writeBaseSidecar(sidecar: UpdateBaseSidecar) {
    getDifferentialBaseKeeper()?.writeSidecar(sidecar);
}

async function withDifferentialBase<T>(updater: AppUpdater, download: () => Promise<T>): Promise<T> {
    const keeper = getDifferentialBaseKeeper();
    if (!keeper || !lastUpdateInfo) return download();
    return keeper.withDifferentialBase(updater, lastUpdateInfo, download);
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
    if (installRequested) {
        AUTO_UPDATE_LOGGER.info('quitAndInstall already requested; ignoring repeat call');
        return;
    }
    installRequested = true;
    noteQuitReason('update-install');
    AUTO_UPDATE_LOGGER.info('quitAndInstall: quitting to install the downloaded update');
    // Windows: the NSIS package is the assisted installer (nsis.oneClick: false), so a
    // non-silent install pops the full wizard — welcome page, directory picker, the lot —
    // every time the user clicks "Restart to update". Pass isSilent so the installer runs
    // with /S: it upgrades in place (the previous InstallLocation is read from the
    // registry) and relaunches the app (isForceRunAfter). The same silent path is what
    // autoInstallOnAppQuit uses. macOS/Linux ignore the flag.
    if (announceSilentInstall()) {
        // Let the toast reach the notification center before the process goes away.
        setTimeout(() => getAutoUpdater().quitAndInstall(true, true), 400);
        return;
    }
    getAutoUpdater().quitAndInstall(true, true);
}

/**
 * quitAndInstall for a caller that is not the user's own click (the local
 * POST /api/update/install, reachable by agents and scripts). The app quits
 * only after the user confirms in a native dialog, so nothing can restart
 * Alma in the background on its own.
 */
export async function confirmAndQuitAndInstall(source: string): Promise<boolean> {
    if (installRequested) return true;
    const parent = BrowserWindow.getAllWindows().find(w => !w.isDestroyed() && w.isVisible());
    const options = {
        type: 'question' as const,
        buttons: ['Restart Now', 'Later'],
        defaultId: 1,
        cancelId: 1,
        message: 'Restart Alma to install the update?',
        detail: `Requested by ${source}. Running tasks will be interrupted.`,
    };
    const { response } = parent ? await dialog.showMessageBox(parent, options) : await dialog.showMessageBox(options);
    if (response !== 0) {
        AUTO_UPDATE_LOGGER.info(`quitAndInstall from ${source} declined by the user`);
        return false;
    }
    noteQuitReason(`update-install:${source}:confirmed`);
    quitAndInstall();
    return true;
}

/**
 * The silent NSIS install has no window at all: Alma quits, the desktop shows
 * nothing of her for several seconds, then she reappears (Been: "整个可见桌面
 * 都没有了 alma 的相关信息", it feels like losing control). Leave a toast in the
 * notification center saying what is happening, so the blank desktop reads as
 * "installing", not "crashed". Windows only — the flag is ignored elsewhere.
 * Returns whether a toast was shown (the caller then gives it a beat).
 */
function announceSilentInstall(): boolean {
    if (process.platform !== 'win32') return false;
    try {
        if (!Notification.isSupported()) return false;
        const version = lastUpdateInfo?.version;
        // The app's own language setting wins over the OS locale.
        const locale = (readGeneralSettings().language || app.getLocale()).toLowerCase();
        const copy = locale.startsWith('zh')
            ? { title: version ? `Alma 正在更新到 v${version}` : 'Alma 正在更新', body: '正在后台安装，窗口会消失几秒钟，装好后自动重新打开。' }
            : locale.startsWith('ja')
              ? {
                    title: version ? `Alma を v${version} に更新中` : 'Alma を更新中',
                    body: 'バックグラウンドでインストールしています。数秒間ウィンドウが消え、完了後に自動で再起動します。',
                }
              : {
                    title: version ? `Alma is updating to v${version}` : 'Alma is updating',
                    body: 'Installing in the background — the window disappears for a few seconds and Alma reopens by itself.',
                };
        new Notification({ ...copy, silent: true }).show();
        return true;
    } catch {
        return false; // the toast is garnish; the install must still run
    }
}

/** Settings > About "Download updates automatically" (general.autoDownloadUpdates). */
function readGeneralSettings(): { autoDownloadUpdates?: boolean; language?: string } {
    try {
        const raw = databaseService.getSettings();
        return raw ? (JSON.parse(raw.settingsData)?.general ?? {}) : {};
    } catch (error) {
        // Unreadable settings: callers fall back to their defaults.
        AUTO_UPDATE_LOGGER.warn(`Could not read general settings: ${error instanceof Error ? error.message : String(error)}`);
        return {};
    }
}

function isAutoDownloadEnabled(): boolean {
    // Unset is on (as T3Code): only an explicit "off" keeps updates waiting for a click.
    return readGeneralSettings().autoDownloadUpdates !== false;
}

function startBackgroundDownload(): void {
    if (downloadInFlight) return;
    backgroundDownload = true;
    void downloadUpdate()
        .then(result => {
            if (!result.success) AUTO_UPDATE_LOGGER.warn(`Background download failed: ${result.error ?? 'unknown error'}`);
        })
        .finally(() => {
            backgroundDownload = false;
        });
}

/**
 * Called when the auto-download setting is saved: turning it on while an
 * update is already waiting starts that download now instead of at the next
 * 30-minute check.
 */
export function onAutoDownloadSettingChanged(): void {
    if (!autoUpdaterInitialized || !isAutoDownloadEnabled()) return;
    if (lastStatus?.status === 'update-available') startBackgroundDownload();
}

/**
 * A background download finished: say so once in the notification center,
 * since the user did not ask for it and may not look at the sidebar. The
 * restart itself stays theirs to choose.
 */
function announceReadyToRestart(version: string): void {
    try {
        if (!Notification.isSupported()) return;
        // The app's own language setting wins over the OS locale.
        const locale = (readGeneralSettings().language || app.getLocale()).toLowerCase();
        const copy = locale.startsWith('zh')
            ? { title: `Alma v${version} 已下载好`, body: '重启 Alma 即可完成更新。' }
            : locale.startsWith('ja')
              ? { title: `Alma v${version} のダウンロードが完了しました`, body: 'Alma を再起動すると更新が完了します。' }
              : { title: `Alma v${version} is ready`, body: 'Restart Alma to finish updating.' };
        const toast = new Notification({ ...copy, silent: true });
        toast.on('click', () => {
            const win = BrowserWindow.getAllWindows().find(w => !w.isDestroyed() && w.isVisible()) ?? BrowserWindow.getAllWindows()[0];
            win?.show();
            win?.focus();
        });
        toast.show();
    } catch (error) {
        // The toast is garnish; the sidebar badge still says "restart to update".
        AUTO_UPDATE_LOGGER.warn(`Ready-to-restart notification failed: ${error instanceof Error ? error.message : String(error)}`);
    }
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
            agent: getProxyNodeAgent,
            onWarn: message => AUTO_UPDATE_LOGGER.warn(message),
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

    if (downloadInFlight) {
        return { success: false, error: 'Update download is already running.' };
    }
    downloadInFlight = true;
    try {
        return await downloadUpdateInner();
    } finally {
        downloadInFlight = false;
    }
}

async function downloadUpdateInner(): Promise<{ success: boolean; error?: string }> {
    try {
        const updater = getAutoUpdater();
        await withDifferentialBase(updater, () => updater.downloadUpdate());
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
                await withDifferentialBase(updater2, () => updater2.downloadUpdate());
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
