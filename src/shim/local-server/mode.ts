// Backend mode for the iOS app.
//
// - 'local'  : default. /api/* requests are intercepted and served from
//              IndexedDB + Capacitor Preferences inside the WebView.
//              No backend connection required; works offline.
// - 'remote' : "Connected" mode. /api/* requests go to the URL set via
//              PhoneSettings → Your Mac, unlocking server-only features
//              (Terminal, Computer Use, MCP stdio, git, etc.).
//
// The mode is persisted via Capacitor Preferences. Components and the
// fetch interceptor read it through getBackendMode() / subscribe via
// onBackendModeChange().

import { Preferences } from '@capacitor/preferences';

export type BackendMode = 'local' | 'remote';

const STORAGE_KEY = 'alma.ios.backendMode';
const EVENT = 'alma:ios:backend-mode-changed';

let cached: BackendMode | undefined;

export async function getBackendMode(): Promise<BackendMode> {
    if (cached !== undefined) return cached;
    try {
        const { value } = await Preferences.get({ key: STORAGE_KEY });
        cached = value === 'remote' ? 'remote' : 'local';
    } catch {
        cached = 'local';
    }
    return cached;
}

export function getBackendModeSync(): BackendMode {
    return cached ?? 'local';
}

export async function setBackendMode(mode: BackendMode): Promise<void> {
    cached = mode;
    await Preferences.set({ key: STORAGE_KEY, value: mode });
    window.dispatchEvent(new CustomEvent(EVENT, { detail: mode }));
}

export function onBackendModeChange(cb: (mode: BackendMode) => void): () => void {
    const handler = (e: Event) => cb((e as CustomEvent<BackendMode>).detail);
    window.addEventListener(EVENT, handler);
    return () => window.removeEventListener(EVENT, handler);
}
