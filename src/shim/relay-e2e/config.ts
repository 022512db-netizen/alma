// Persisted end-to-end-encryption pairing config for the iOS app.
//
// When E2E is active the renderer's backend base URL is a sentinel host that
// the bridge (bridge.ts) intercepts and tunnels through the encrypted relay
// client. The relay origin + connect code live here, set from the desktop
// pairing deep link and never placed in any URL the relay can read.

import { Preferences } from '@capacitor/preferences';

const KEY_ENABLED = 'alma.ios.e2e.enabled';
const KEY_ORIGIN = 'alma.ios.e2e.relayOrigin';
const KEY_CODE = 'alma.ios.e2e.code';
const EVENT = 'alma:ios:e2e-config-changed';

export interface E2EConfig {
    enabled: boolean;
    relayOrigin: string;
    code: string;
    /**
     * The host's LAN-direct tunnel socket (ws://host:port/__alma_e2e__),
     * dialled before the relay. Only a desktop handoff window has one: its
     * app found the host answering on this network.
     */
    directUrl?: string;
}

let cache: E2EConfig = { enabled: false, relayOrigin: '', code: '' };
let loadPromise: Promise<E2EConfig> | null = null;

/** Desktop handoff sessions must never persist pairing secrets on another PC. */
export function setSessionE2EConfig(relayOrigin: string, code: string, directUrl?: string): void {
    cache = { enabled: true, relayOrigin, code, ...(directUrl ? { directUrl } : {}) };
    loadPromise = Promise.resolve(cache);
    window.dispatchEvent(new CustomEvent(EVENT, { detail: cache }));
}

/**
 * The LAN road failed: the rest of the session goes through the relay. No
 * change event: the caller replaces its client itself.
 */
export function dropSessionDirect(): void {
    if (!cache.directUrl) return;
    const { directUrl: _gone, ...rest } = cache;
    cache = rest;
}

/** Idempotent load — safe to await from any code path before reading the cache. */
export function ensureE2ELoaded(): Promise<E2EConfig> {
    if (!loadPromise) loadPromise = consumeHashPairing().then(() => loadE2EConfig());
    return loadPromise;
}

/**
 * Web-app pairing: the desktop QR points at the hosted mobile web app with the
 * pairing in the URL FRAGMENT — `https://…/#connect?u=<origin>&k=<code>&e2e=1`.
 * Fragments are never sent over the network, so the relay/static host can't
 * see the code. Consume it before anything reads the config, then scrub the
 * hash (and thus the secret) from the address bar / history.
 */
async function consumeHashPairing(): Promise<void> {
    try {
        const hash = window.location.hash;
        if (!hash.startsWith('#connect?')) return;
        const params = new URLSearchParams(hash.slice('#connect?'.length));
        const origin = params.get('u') || '';
        const code = params.get('k') || '';
        const e2e = params.get('e2e') === '1';
        if (!/^https?:\/\//.test(origin)) return;

        if (e2e && code) {
            cache = { enabled: true, relayOrigin: origin.replace(/\/+$/, ''), code };
            await Promise.all([
                Preferences.set({ key: KEY_ENABLED, value: 'true' }),
                Preferences.set({ key: KEY_ORIGIN, value: cache.relayOrigin }),
                Preferences.set({ key: KEY_CODE, value: cache.code }),
            ]);
        } else {
            // Plaintext pairing: the origin (which embeds the code path) IS the
            // backend base URL. Persist via the ordinary remote-URL setting.
            const { setRemoteApiBaseURL } = await import('../lib/apiBase');
            await setRemoteApiBaseURL(origin);
        }
        const { setBackendMode } = await import('../local-server/mode');
        await setBackendMode('remote');
        window.history.replaceState(null, '', window.location.pathname + window.location.search);
    } catch {
        // A malformed pairing hash must never block boot.
    }
}

/** Load persisted config into the sync cache. Call once at boot. */
export async function loadE2EConfig(): Promise<E2EConfig> {
    try {
        const [enabled, relayOrigin, code] = await Promise.all([
            Preferences.get({ key: KEY_ENABLED }),
            Preferences.get({ key: KEY_ORIGIN }),
            Preferences.get({ key: KEY_CODE }),
        ]);
        cache = {
            enabled: enabled.value === 'true',
            relayOrigin: relayOrigin.value ?? '',
            code: code.value ?? '',
        };
    } catch {
        cache = { enabled: false, relayOrigin: '', code: '' };
    }
    return cache;
}

export function getE2EConfigSync(): E2EConfig {
    return cache;
}

export function isE2EActiveSync(): boolean {
    return cache.enabled && cache.relayOrigin.length > 0 && cache.code.length > 0;
}

export async function setE2EConfig(relayOrigin: string, code: string): Promise<void> {
    cache = { enabled: true, relayOrigin: relayOrigin.replace(/\/+$/, ''), code };
    await Promise.all([
        Preferences.set({ key: KEY_ENABLED, value: 'true' }),
        Preferences.set({ key: KEY_ORIGIN, value: cache.relayOrigin }),
        Preferences.set({ key: KEY_CODE, value: cache.code }),
    ]);
    window.dispatchEvent(new CustomEvent(EVENT, { detail: cache }));
}

export async function clearE2EConfig(): Promise<void> {
    cache = { enabled: false, relayOrigin: '', code: '' };
    await Promise.all([Preferences.remove({ key: KEY_ENABLED }), Preferences.remove({ key: KEY_ORIGIN }), Preferences.remove({ key: KEY_CODE })]);
    window.dispatchEvent(new CustomEvent(EVENT, { detail: cache }));
}

export function onE2EConfigChange(cb: (config: E2EConfig) => void): () => void {
    const handler = (e: Event) => cb((e as CustomEvent<E2EConfig>).detail);
    window.addEventListener(EVENT, handler);
    return () => window.removeEventListener(EVENT, handler);
}
