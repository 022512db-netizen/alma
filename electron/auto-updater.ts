import { app, BrowserWindow, dialog } from 'electron';
import electronUpdater from 'electron-updater';
import type { AppInfo, AutoUpdateStatusPayload, ManualUpdateResult } from '../src/types/auto-update';

const { autoUpdater } = electronUpdater;

const AUTO_UPDATE_LOGGER = {
    log: (message: string) => console.log('[auto-update]', message),
    info: (message: string) => console.info('[auto-update]', message),
    warn: (message: string) => console.warn('[auto-update]', message),
    error: (message: string) => console.error('[auto-update]', message),
};

// Configure electron-updater logger
autoUpdater.logger = {
    info: AUTO_UPDATE_LOGGER.info,
    warn: AUTO_UPDATE_LOGGER.warn,
    error: AUTO_UPDATE_LOGGER.error,
    debug: AUTO_UPDATE_LOGGER.log,
};

const SUPPORTED_PLATFORMS = new Set(['darwin', 'win32', 'linux']);
const UNSUPPORTED_MESSAGE = 'Auto-update is only available for packaged builds.';

let autoUpdaterInitialized = false;
let manualCheckInProgress = false;
let lastStatus: AutoUpdateStatusPayload = isAutoUpdateSupported() ? { status: 'idle' } : { status: 'unsupported', detail: UNSUPPORTED_MESSAGE };

function broadcastStatus(payload: AutoUpdateStatusPayload) {
    lastStatus = payload;
    BrowserWindow.getAllWindows().forEach(window => {
        window.webContents.send('auto-update-status', payload);
    });
}

function registerAutoUpdaterListeners() {
    autoUpdater.on('checking-for-update', () => {
        AUTO_UPDATE_LOGGER.info('Checking for updates...');
        broadcastStatus({ status: 'checking', triggeredByUser: manualCheckInProgress });
    });

    autoUpdater.on('update-available', info => {
        AUTO_UPDATE_LOGGER.info(`Update available: ${info.version}`);
        broadcastStatus({
            status: 'update-available',
            version: info.version,
            triggeredByUser: manualCheckInProgress,
        });
    });

    autoUpdater.on('update-not-available', info => {
        AUTO_UPDATE_LOGGER.info(`No update available. Current version: ${info.version}`);
        broadcastStatus({ status: 'update-not-available', triggeredByUser: manualCheckInProgress });
    });

    autoUpdater.on('download-progress', progress => {
        AUTO_UPDATE_LOGGER.info(`Download progress: ${progress.percent.toFixed(2)}% (${progress.transferred}/${progress.total})`);
        broadcastStatus({
            status: 'downloading',
            percent: progress.percent,
            transferred: progress.transferred,
            total: progress.total,
            triggeredByUser: manualCheckInProgress,
        });
    });

    autoUpdater.on('update-downloaded', info => {
        AUTO_UPDATE_LOGGER.info(`Update downloaded: ${info.version}`);
        broadcastStatus({
            status: 'update-downloaded',
            version: info.version,
            triggeredByUser: manualCheckInProgress,
        });

        // Show dialog to prompt user to restart
        dialog
            .showMessageBox({
                type: 'info',
                title: 'Update Ready',
                message: 'A new version has been downloaded. Restart the application to apply the update.',
                buttons: ['Restart Now', 'Later'],
                defaultId: 0,
                cancelId: 1,
            })
            .then(({ response }) => {
                if (response === 0) {
                    autoUpdater.quitAndInstall(false, true);
                }
            });
    });

    autoUpdater.on('error', error => {
        AUTO_UPDATE_LOGGER.error(`Update error: ${error.message}`);
        broadcastStatus({ status: 'error', detail: error.message, triggeredByUser: manualCheckInProgress });
    });
}

export function isAutoUpdateSupported() {
    return app.isPackaged && SUPPORTED_PLATFORMS.has(process.platform);
}

export function getLastAutoUpdateStatus(): AutoUpdateStatusPayload {
    return lastStatus;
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

    // Configure auto-updater
    autoUpdater.autoDownload = true;
    autoUpdater.autoInstallOnAppQuit = true;

    registerAutoUpdaterListeners();

    // Check for updates on startup (after 3 seconds)
    setTimeout(() => {
        autoUpdater.checkForUpdates().catch(error => {
            AUTO_UPDATE_LOGGER.error(`Failed to check for updates: ${error.message}`);
        });
    }, 3000);

    // Check for updates every 30 minutes
    setInterval(
        () => {
            autoUpdater.checkForUpdates().catch(error => {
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

    return new Promise(resolve => {
        const cleanup = () => {
            manualCheckInProgress = false;
            autoUpdater.removeListener('update-available', onAvailable);
            autoUpdater.removeListener('update-not-available', onNotAvailable);
            autoUpdater.removeListener('update-downloaded', onDownloaded);
            autoUpdater.removeListener('error', onError);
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

        autoUpdater.once('update-available', onAvailable);
        autoUpdater.once('update-not-available', onNotAvailable);
        autoUpdater.once('update-downloaded', onDownloaded);
        autoUpdater.once('error', onError);

        autoUpdater.checkForUpdates().catch(onError);
    });
}

export function quitAndInstall() {
    autoUpdater.quitAndInstall(false, true);
}
