/**
 * Plugin sign-in on a machine with no browser (alma-server).
 *
 * Auth plugins sign in by opening a browser: Cursor opens a login page and
 * polls, Codex opens an OAuth page that redirects to a callback server on
 * 127.0.0.1:1455. On a headless server neither works — there is no browser to
 * open, and the redirect lands on the *user's* computer, where nothing listens.
 *
 * So in headless mode the links a plugin opens while it is signing in are
 * handed to the web UI instead (the user opens them on their own computer),
 * and an OAuth callback can be completed by pasting the address the browser
 * was sent to. An SSH-forwarded callback port still works: the callback server
 * keeps listening on the server, and whichever arrives first wins.
 */

import { randomUUID } from 'node:crypto';

export type RemoteSignInKind = 'link' | 'callback';

export interface RemoteSignInPrompt {
    id: string;
    pluginId: string;
    kind: RemoteSignInKind;
    url: string;
    /** For `callback`: where the browser will be sent, e.g. http://localhost:1455/auth/callback */
    callbackUrl?: string;
    createdAt: number;
}

interface CallbackEntry {
    prompt: RemoteSignInPrompt;
    expectedState?: string;
    resolve: (value: { code: string; state?: string } | null) => void;
}

const LINK_TTL_MS = 15 * 60 * 1000;

const links = new Map<string, RemoteSignInPrompt>();
const callbacks = new Map<string, CallbackEntry>();
/** Sign-ins in flight: plugin id → how to end its authenticate() early. */
const flights = new Set<{ pluginId: string; cancel: () => void }>();

export function isRemoteSignInHost(): boolean {
    return process.env.ALMA_HEADLESS === '1';
}

/**
 * Bracket a provider's authenticate() call. Links opened outside a sign-in are
 * not sign-in links and are not offered to the web UI.
 *
 * Cancelling a plugin's link prompt settles the sign-in with `cancelled()`.
 * A poll-based plugin (Cursor) cannot be stopped from here, so its
 * authenticate() keeps polling until its own timeout, but the UI is released.
 */
export async function runSignIn<T>(pluginId: string, task: () => Promise<T>, cancelled: () => T): Promise<T> {
    let flight!: { pluginId: string; cancel: () => void };
    const cancel = new Promise<T>(resolve => {
        flight = { pluginId, cancel: () => resolve(cancelled()) };
    });
    flights.add(flight);
    try {
        return await Promise.race([task(), cancel]);
    } finally {
        flights.delete(flight);
        for (const [id, prompt] of links) {
            if (prompt.pluginId === pluginId && ![...flights].some(f => f.pluginId === pluginId)) links.delete(id);
        }
    }
}

export function offerLink(pluginId: string, url: string): boolean {
    if (!isRemoteSignInHost() || ![...flights].some(f => f.pluginId === pluginId)) return false;
    const prompt: RemoteSignInPrompt = { id: randomUUID(), pluginId, kind: 'link', url, createdAt: Date.now() };
    links.set(prompt.id, prompt);
    console.log(`[alma-server] Sign-in for ${pluginId}: open this link on your own computer:\n  ${url}`);
    return true;
}

/**
 * Register an OAuth callback that the web UI can complete by pasting the
 * redirected address. Returns an unregister function.
 */
export function offerCallback(
    pluginId: string,
    authUrl: string,
    callbackUrl: string,
    resolve: (value: { code: string; state?: string } | null) => void
): () => void {
    let expectedState: string | undefined;
    try {
        expectedState = new URL(authUrl).searchParams.get('state') || undefined;
    } catch {
        // Not a parseable URL; the pasted address is then accepted without a state check.
    }
    const prompt: RemoteSignInPrompt = {
        id: randomUUID(),
        pluginId,
        kind: 'callback',
        url: authUrl,
        callbackUrl,
        createdAt: Date.now(),
    };
    callbacks.set(prompt.id, { prompt, expectedState, resolve });
    console.log(
        `[alma-server] Sign-in for ${pluginId}: open this link on your own computer:\n  ${authUrl}\n` +
            `  After signing in, your browser goes to ${callbackUrl}… and shows an error page.\n` +
            `  Paste that address into the sign-in dialog in the web UI.`
    );
    return () => {
        callbacks.delete(prompt.id);
    };
}

export function listPrompts(): RemoteSignInPrompt[] {
    const now = Date.now();
    for (const [id, prompt] of links) {
        if (now - prompt.createdAt > LINK_TTL_MS) links.delete(id);
    }
    return [...callbacks.values()].map(entry => entry.prompt).concat([...links.values()]);
}

export type CompleteResult = { ok: true } | { ok: false; error: string };

/**
 * Parse what the user pasted: the full redirected address, or just its query.
 */
export function parseCallbackInput(input: string): { code?: string; state?: string; error?: string } | null {
    const text = input.trim();
    if (!text) return null;
    let params: URLSearchParams;
    try {
        params = new URL(text).searchParams;
    } catch {
        params = new URLSearchParams(text.startsWith('?') ? text.slice(1) : text.includes('?') ? text.slice(text.indexOf('?') + 1) : text);
    }
    return {
        code: params.get('code') || undefined,
        state: params.get('state') || undefined,
        error: params.get('error') || undefined,
    };
}

export function completeCallback(promptId: string, input: string): CompleteResult {
    const entry = callbacks.get(promptId);
    if (!entry) return { ok: false, error: 'This sign-in has already finished or timed out.' };
    const parsed = parseCallbackInput(input);
    if (!parsed || (!parsed.code && !parsed.error)) {
        return { ok: false, error: 'That address has no authorization code in it.' };
    }
    if (parsed.error) {
        callbacks.delete(promptId);
        entry.resolve(null);
        return { ok: false, error: `Sign-in was refused: ${parsed.error}` };
    }
    if (entry.expectedState && parsed.state !== entry.expectedState) {
        return { ok: false, error: 'That address belongs to a different sign-in. Paste the one from this sign-in.' };
    }
    callbacks.delete(promptId);
    entry.resolve({ code: parsed.code!, state: parsed.state });
    return { ok: true };
}

export function cancelPrompt(promptId: string): boolean {
    const entry = callbacks.get(promptId);
    const link = links.get(promptId);
    const pluginId = entry?.prompt.pluginId ?? link?.pluginId;
    if (!pluginId) return false;
    // Settle the sign-in as cancelled first, so the plugin's own failure for
    // the aborted flow (resolved below) does not surface as an error.
    for (const flight of flights) {
        if (flight.pluginId === pluginId) flight.cancel();
    }
    callbacks.delete(promptId);
    links.delete(promptId);
    entry?.resolve(null);
    return true;
}

/** Test-only reset. */
export function __resetRemoteSignInForTests(): void {
    links.clear();
    callbacks.clear();
    flights.clear();
}
