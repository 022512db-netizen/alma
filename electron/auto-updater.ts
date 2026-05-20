import { app, BrowserWindow } from 'electron';
import { existsSync } from 'fs';
import { join, dirname } from 'path';
import { fileURLToPath } from 'url';
import { createRequire } from 'node:module';
import type { AppUpdater, UpdateInfo } from 'electron-updater';
import type { AppInfo, AutoUpdateStatusPayload, ManualUpdateResult } from '../src/types/auto-update';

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
// Captured from UpdateInfo.files[0].size on `update-available`. Persisted so
// we can keep showing the total package size even when `download-progress`
// events are sparse or report only differential-delta totals.
let cachedTotalSize: number | undefined;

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
        broadcastStatus({
            status: 'update-available',
            version: info.version,
            triggeredByUser: manualCheckInProgress,
            totalSize: cachedTotalSize,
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
        // Prefer the package size we captured at update-available time over
        // the per-event `total` — differential downloads sometimes report
        // delta-only totals, which would make the displayed total shrink
        // mid-download.
        const total = cachedTotalSize ?? progress.total;
        broadcastStatus({
            status: 'downloading',
            percent: progress.percent,
            transferred: progress.transferred,
            total,
            bytesPerSecond: progress.bytesPerSecond,
            totalSize: cachedTotalSize,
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
        });
        // Note: We no longer show a dialog here - the frontend handles the restart confirmation
    });

    updater.on('error', error => {
        AUTO_UPDATE_LOGGER.error(`Update error: ${error.message}`);
        broadcastStatus({ status: 'error', detail: error.message, triggeredByUser: manualCheckInProgress });
    });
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

    autoUpdaterInitialized = true;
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
                const cachePath = join(app.getPath('userData'), 'pending');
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

        AUTO_UPDATE_LOGGER.error(`Failed to download update: ${message}`);
        return { success: false, error: message };
    }
}
