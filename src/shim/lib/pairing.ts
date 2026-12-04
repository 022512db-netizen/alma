// One-tap pairing with the desktop. The Mac's Remote Access screen shows a
// QR that encodes a deep link; the same link is what the user copies when
// the camera route isn't available.
//
//   plaintext: alma://connect?u=<https relay connect URL>
//   encrypted: alma://connect?u=<relay origin>&k=<connect code>&e2e=1
//
// `applyPairingLink` persists the pairing, flips the backend mode to remote
// and reloads so every service re-initializes against the new backend.

import { getRemoteApiBaseURL, setRemoteApiBaseURL } from './apiBase';
import { setBackendMode } from '../local-server/mode';
import { setE2EConfig, clearE2EConfig, ensureE2ELoaded } from '../relay-e2e/config';

export interface ParsedPairing {
    /** Relay origin (E2E) or the full connect URL (plaintext). */
    target: string;
    e2e: boolean;
    code: string;
    host: string;
}

export function parsePairingLink(raw: string): ParsedPairing | null {
    let parsed: URL;
    try {
        parsed = new URL(raw.trim());
    } catch {
        return null;
    }
    if (parsed.protocol !== 'alma:') return null;
    if ((parsed.hostname || parsed.pathname.replace(/^\/+/, '')) !== 'connect') return null;
    const target = parsed.searchParams.get('u');
    if (!target || !/^https?:\/\//.test(target)) return null;
    const e2e = parsed.searchParams.get('e2e') === '1';
    const code = parsed.searchParams.get('k') || '';
    let host = target;
    try {
        host = new URL(target).host;
    } catch {
        /* keep raw target */
    }
    return { target, e2e, code, host };
}

export async function applyPairing(p: ParsedPairing): Promise<void> {
    if (p.e2e && p.code) {
        // Encrypted pairing: store the relay origin + code out-of-band; the
        // apiServer shim then reports the sentinel base the bridge tunnels.
        await setE2EConfig(p.target, p.code);
    } else {
        await clearE2EConfig();
        await setRemoteApiBaseURL(p.target);
    }
    await setBackendMode('remote');
    window.location.reload();
}

export type PairingResult = 'applied' | 'cancelled' | 'invalid';

/**
 * Parse + persist a pairing link. With `confirm`, the user is asked first
 * (used for deep links that arrive from outside the app, where a stray tap
 * on a malicious link must never silently repoint the app).
 */
export async function applyPairingLink(raw: string, opts: { confirm?: boolean } = {}): Promise<PairingResult> {
    const p = parsePairingLink(raw);
    if (!p) return 'invalid';
    if (opts.confirm) {
        const security = p.e2e ? 'End-to-end encrypted.' : 'Not end-to-end encrypted.';
        if (!window.confirm(`Connect this iPhone to Alma on ${p.host}?\n${security}`)) return 'cancelled';
    }
    await applyPairing(p);
    return 'applied';
}

export interface PairingInfo {
    host: string;
    e2e: boolean;
}

/** The Mac this phone is paired with, or null when nothing is stored. */
export async function getPairingInfo(): Promise<PairingInfo | null> {
    const e2e = await ensureE2ELoaded();
    if (e2e.enabled && e2e.relayOrigin) {
        let host = e2e.relayOrigin;
        try {
            host = new URL(e2e.relayOrigin).host;
        } catch {
            /* keep raw origin */
        }
        return { host, e2e: true };
    }
    const url = await getRemoteApiBaseURL();
    if (!url) return null;
    let host = url;
    try {
        host = new URL(url).host;
    } catch {
        /* keep raw url */
    }
    return { host, e2e: false };
}

/**
 * Drop the stored pairing and go back to phone-only mode, then reload so
 * every service re-initializes against the local backend.
 */
export async function forgetPairing(): Promise<void> {
    await clearE2EConfig();
    await setRemoteApiBaseURL(null);
    await setBackendMode('local');
    window.location.reload();
}
