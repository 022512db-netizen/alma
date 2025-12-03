import { app, BrowserWindow, dialog } from 'electron';
import { existsSync } from 'fs';
import { join } from 'path';
import type { AppUpdater } from 'electron-updater';
import type { AppInfo, AutoUpdateStatusPayload, ManualUpdateResult } from '../src/types/auto-update';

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
        // eslint-disable-next-line @typescript-eslint/no-require-imports, @typescript-eslint/no-var-requires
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

function getInitialStatus(): AutoUpdateStatusPayload {
    if (lastStatus === null) {
        lastStatus = isAutoUpdateSupported() ? { status: 'idle' } : { status: 'unsupported', detail: UNSUPPORTED_MESSAGE };
    }
    return lastStatus;
}

function broadcastStatus(payload: AutoUpdateStatusPayload) {
    lastStatus = payload;
    BrowserWindow.getAllWindows().forEach(window => {
        window.webContents.send('auto-update-status', payload);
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
        broadcastStatus({
            status: 'update-available',
            version: info.version,
            triggeredByUser: manualCheckInProgress,
        });
    });

    updater.on('update-not-available', info => {
        AUTO_UPDATE_LOGGER.info(`No update available. Current version: ${info.version}`);
        broadcastStatus({ status: 'update-not-available', triggeredByUser: manualCheckInProgress });
    });

    updater.on('download-progress', progress => {
        AUTO_UPDATE_LOGGER.info(`Download progress: ${progress.percent.toFixed(2)}% (${progress.transferred}/${progress.total})`);
        broadcastStatus({
            status: 'downloading',
            percent: progress.percent,
            transferred: progress.transferred,
            total: progress.total,
            triggeredByUser: manualCheckInProgress,
        });
    });

    updater.on('update-downloaded', info => {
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
                    updater.quitAndInstall(false, true);
                }
            });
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
    updater.autoDownload = true;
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
