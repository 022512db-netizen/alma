/**
 * Main-process side of the in-app browser's environments
 * (shared/lib/browserEnvironments.ts): which environments exist, the Electron
 * session behind each, keeping proxy settings applied to all of them, and
 * wiping an environment's data when it is deleted.
 */
import { session } from './headless/electron-shim';
import { databaseService } from './database-sqlite';
import { applyProxyToSession, onNetworkSettingsChanged } from './network';
import {
    DEFAULT_BROWSER_ENV_ID,
    findBrowserEnvironment,
    normalizeBrowserEnvironments,
    partitionForEnv,
    type BrowserEnvironment,
} from '../shared/lib/browserEnvironments';

export function getBrowserEnvironments(): BrowserEnvironment[] {
    try {
        const raw = databaseService.getSettings();
        const data = raw?.settingsData ? JSON.parse(raw.settingsData) : {};
        return normalizeBrowserEnvironments(data?.browser?.environments);
    } catch {
        // Unreadable settings: only the default environment exists.
        return [];
    }
}

/** The environment a guest's session belongs to, or null when it is not a browser session. */
export function environmentOfSession(ses: Electron.Session): { id: string; name: string } | null {
    if (ses === session.fromPartition(partitionForEnv(DEFAULT_BROWSER_ENV_ID))) return { id: DEFAULT_BROWSER_ENV_ID, name: 'Default' };
    for (const env of getBrowserEnvironments()) {
        if (ses === session.fromPartition(partitionForEnv(env.id))) return { id: env.id, name: env.name };
    }
    return null;
}

/** Resolve a name or id the agent passed; throws with the list of names when unknown. */
export function resolveBrowserEnvironment(idOrName: string): string {
    const envs = getBrowserEnvironments();
    const found = findBrowserEnvironment(envs, idOrName);
    if (found === 'default') return DEFAULT_BROWSER_ENV_ID;
    if (found) return found.id;
    const names = ['default', ...envs.map(e => e.name)].map(n => JSON.stringify(n)).join(', ');
    throw new Error(`No browser environment named ${JSON.stringify(idOrName)}. Environments: ${names}.`);
}

// Sessions the proxy has been applied to, so a settings change re-applies it.
const configured = new Set<Electron.Session>();
let listening = false;

/**
 * Keep the configured proxy applied to a browser session. The default
 * environment used to get it only when a headless tool first ran; every
 * environment now gets it when its first page attaches, and again whenever
 * network settings change.
 */
export function configureBrowserSession(ses: Electron.Session): void {
    if (!listening) {
        listening = true;
        onNetworkSettingsChanged(() => {
            for (const s of configured) {
                void applyProxyToSession(s).catch(err => console.warn('[browser-env] proxy re-apply failed:', err));
            }
        });
    }
    if (configured.has(ses)) return;
    configured.add(ses);
    void applyProxyToSession(ses).catch(err => console.warn('[browser-env] proxy apply failed:', err));
}

/** A <webview> guest attached: configure its session if it is one of the browser's. */
export function onBrowserGuestCreated(contents: Electron.WebContents): void {
    if (environmentOfSession(contents.session)) configureBrowserSession(contents.session);
}

/** Wipe everything a deleted environment stored: cookies, storage, cache. Never the default. */
export async function clearBrowserEnvironment(envId: string): Promise<void> {
    if (!envId || envId === DEFAULT_BROWSER_ENV_ID) throw new Error('The default environment cannot be cleared this way.');
    const partition = partitionForEnv(envId);
    if (partition === partitionForEnv(DEFAULT_BROWSER_ENV_ID)) throw new Error('Invalid environment id.');
    const ses = session.fromPartition(partition);
    await ses.clearStorageData();
    await ses.clearCache();
    configured.delete(ses);
}
