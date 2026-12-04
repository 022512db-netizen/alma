// Resolves the Alma API base URL for the iOS client.
//
// Resolution order:
//   1. Build-time override (VITE_ALMA_API_URL) — useful for dev/staging
//   2. Persisted user setting (Capacitor Preferences) — set from Settings UI
//   3. null (caller decides: usually triggers an onboarding gate)

import { Preferences } from '@capacitor/preferences';

const STORAGE_KEY = 'alma.ios.apiBaseURL';
const ENV_KEY = 'VITE_ALMA_API_URL';

let cached: string | null | undefined;

export async function getRemoteApiBaseURL(): Promise<string | null> {
    if (cached !== undefined) return cached;

    const env = (import.meta as ImportMeta & { env?: Record<string, string | undefined> }).env;
    const fromEnv = env?.[ENV_KEY];
    if (fromEnv && fromEnv.length > 0) {
        cached = normalise(fromEnv);
        return cached;
    }

    try {
        const { value } = await Preferences.get({ key: STORAGE_KEY });
        cached = value && value.length > 0 ? normalise(value) : null;
    } catch {
        cached = null;
    }
    return cached;
}

export async function setRemoteApiBaseURL(url: string | null): Promise<void> {
    cached = url ? normalise(url) : null;
    if (cached) {
        await Preferences.set({ key: STORAGE_KEY, value: cached });
    } else {
        await Preferences.remove({ key: STORAGE_KEY });
    }
}

function normalise(url: string): string {
    return url.replace(/\/+$/, '');
}
