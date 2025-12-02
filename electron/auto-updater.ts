import { app, autoUpdater, BrowserWindow } from 'electron';
import { makeUserNotifier, updateElectronApp, UpdateSourceType } from 'update-electron-app';
import type { AppInfo, AutoUpdateStatusPayload, ManualUpdateResult } from '../src/types/auto-update';

const AUTO_UPDATE_LOGGER = {
    log: (message: string) => console.log('[auto-update]', message),
    info: (message: string) => console.info('[auto-update]', message),
    warn: (message: string) => console.warn('[auto-update]', message),
    error: (message: string) => console.error('[auto-update]', message),
};

const SUPPORTED_PLATFORMS = new Set(['darwin', 'win32']);
const UNSUPPORTED_MESSAGE = 'Auto-update is only available for packaged builds on macOS or Windows.';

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
        broadcastStatus({ status: 'checking', triggeredByUser: manualCheckInProgress });
    });

    autoUpdater.on('update-available', (_event: unknown, _notes: unknown, releaseName?: string) => {
        broadcastStatus({ status: 'update-available', version: releaseName ?? undefined, triggeredByUser: manualCheckInProgress });
    });

    autoUpdater.on('update-not-available', () => {
        broadcastStatus({ status: 'update-not-available', triggeredByUser: manualCheckInProgress });
    });

    autoUpdater.on('update-downloaded', (_event: unknown, _notes: unknown, releaseName?: string) => {
        broadcastStatus({ status: 'update-downloaded', version: releaseName ?? undefined, triggeredByUser: manualCheckInProgress });
    });

    autoUpdater.on('error', (error: unknown) => {
        const detail = error instanceof Error ? error.message : String(error);
        broadcastStatus({ status: 'error', detail, triggeredByUser: manualCheckInProgress });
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

    registerAutoUpdaterListeners();

    updateElectronApp({
        updateSource: {
            type: UpdateSourceType.ElectronPublicUpdateService,
            repo: 'yetone/alma',
        },
        updateInterval: '30 minutes',
        notifyUser: true,
        logger: AUTO_UPDATE_LOGGER,
        onNotifyUser: makeUserNotifier({
            title: 'Alma Update Ready',
            detail: 'A new Alma build has been downloaded. Restart now to finish installing the update?',
            restartButtonText: 'Restart & Update',
            laterButtonText: 'Later',
        }),
    });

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

        const onAvailable = (_event: unknown, _notes: string | undefined, releaseName?: string) => {
            cleanup();
            resolve({ status: 'update-available', version: releaseName ?? undefined });
        };

        const onNotAvailable = () => {
            cleanup();
            resolve({ status: 'update-not-available' });
        };

        const onDownloaded = (_event: unknown, _notes: string | undefined, releaseName?: string) => {
            cleanup();
            resolve({ status: 'update-downloaded', version: releaseName ?? undefined });
        };

        const onError = (error: unknown) => {
            const message = error instanceof Error ? error.message : String(error);
            cleanup();
            resolve({ status: 'error', message });
        };

        autoUpdater.once('update-available', onAvailable);
        autoUpdater.once('update-not-available', onNotAvailable);
        autoUpdater.once('update-downloaded', onDownloaded);
        autoUpdater.once('error', onError);

        try {
            autoUpdater.checkForUpdates();
        } catch (error) {
            onError(error);
        }
    });
}
