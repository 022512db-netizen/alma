// almaApp bridge — desktop exposes app metadata and lifecycle helpers
// (getAppInfo, restart, openLogs, etc.). On iOS we surface app version /
// build via @capacitor/app and stub the rest with warnings.

import { App } from '@capacitor/app';
import { Device } from '@capacitor/device';

let cachedInfo: { name: string; version: string; build?: string; platform: 'ios' } | null = null;

async function readInfo() {
    if (cachedInfo) return cachedInfo;
    try {
        const info = await App.getInfo();
        cachedInfo = {
            name: info.name ?? 'Alma',
            version: info.version ?? '0.0.0',
            build: info.build,
            platform: 'ios',
        };
    } catch {
        cachedInfo = { name: 'Alma', version: '0.0.0', platform: 'ios' };
    }
    return cachedInfo;
}

// Mirror the desktop preload `almaApp` bridge surface (electron/preload.ts):
// the auto-update listener calls getInfo()/onAutoUpdateStatus() at startup and
// About/General settings call the rest. iOS has no in-app updater (App Store
// handles updates), so update methods are inert.
const noopUnsub = () => () => {};

export const almaAppShim = {
    async getInfo() {
        const info = await readInfo();
        const dev = await Device.getInfo().catch(() => null);
        return {
            name: info.name,
            version: info.version,
            build: info.build,
            platform: 'ios',
            arch: dev?.iOSVersion ? `ios-${dev.iOSVersion}` : 'ios',
        };
    },
    // App Store manages updates on iOS — report "no update available".
    async checkForUpdates() {
        return { available: false, version: null as string | null };
    },
    async getUpdateInfo() {
        return null;
    },
    async downloadUpdate() {
        return { ok: false as const };
    },
    async quitAndInstall() {
        // Apple HIG forbids programmatic quit; do nothing.
    },
    onAutoUpdateStatus: noopUnsub,
    async setAutoStart(_enabled: boolean) {
        return false;
    },
    async getAutoStart() {
        return false;
    },
    async setDockVisibility(_visible: boolean) {
        return undefined;
    },
    async setAppIcon(_icon: string) {
        return false;
    },
};
