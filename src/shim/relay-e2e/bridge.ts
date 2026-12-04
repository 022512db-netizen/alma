// iOS bridge that routes the renderer's backend traffic through the encrypted
// relay tunnel when E2E is active.
//
// In E2E mode the apiServer shim reports the sentinel base URL below. The
// renderer keeps calling ordinary fetch()/new WebSocket() against it; we
// intercept anything aimed at the sentinel host and tunnel it through a
// RelayE2EClient so the relay only ever sees ciphertext. Everything else
// (real network, local-mode requests) passes through untouched.

import { RelayE2EClient } from '@/lib/relayE2E/client';
import { registerPhoneReconnect, setPhoneConnectionState } from '@/lib/phoneConnection';
import { dropSessionDirect, getE2EConfigSync, isE2EActiveSync, onE2EConfigChange } from './config';

export const E2E_SENTINEL_HOST = 'alma-e2e.local';
export const E2E_SENTINEL_BASE = `https://${E2E_SENTINEL_HOST}`;

let installed = false;
let client: RelayE2EClient | null = null;
let RealWebSocket: typeof WebSocket;

function relayPeerLabel(origin: string): string {
    try {
        return new URL(origin).host;
    } catch {
        return origin;
    }
}

/** A LAN-direct handshake that has not answered in this long gives way to the relay. */
const DIRECT_CONNECT_TIMEOUT_MS = 3_000;

/** Clients dialled to the host's LAN-direct socket rather than the relay. */
const directClients = new WeakSet<RelayE2EClient>();
/** Clients whose handshake finished: a request on one may have reached the host. */
const everReady = new WeakSet<RelayE2EClient>();

function getClient(): RelayE2EClient {
    const cfg = getE2EConfigSync();
    if (!client) {
        const direct = cfg.directUrl;
        const peer = relayPeerLabel(direct ? direct.replace(/^ws/, 'http') : cfg.relayOrigin);
        const mine = new RelayE2EClient({
            serverUrl: cfg.relayOrigin,
            code: cfg.code,
            ...(direct ? { directUrl: direct, connectTimeoutMs: DIRECT_CONNECT_TIMEOUT_MS } : {}),
            WebSocketImpl: RealWebSocket as unknown as ConstructorParameters<typeof RelayE2EClient>[0]['WebSocketImpl'],
            onStateChange: (state, error) => {
                if (state === 'ready') everReady.add(mine);
                // A replaced client must not narrate over its successor.
                if (client !== mine) return;
                // The LAN road failed or went away (this computer left the
                // network): the rest of the session takes the relay, and the
                // renderer's reconnect loops re-dial through it.
                if (direct && (state === 'error' || state === 'closed')) {
                    dropSessionDirect();
                    client = null;
                    void getClient()
                        .connect()
                        .catch(() => {});
                    return;
                }
                setPhoneConnectionState({
                    kind: 'relay',
                    peer,
                    status: state === 'ready' ? 'online' : state === 'connecting' ? 'connecting' : state === 'error' ? 'error' : 'offline',
                    error,
                });
            },
        });
        if (direct) directClients.add(mine);
        client = mine;
        setPhoneConnectionState({ kind: 'relay', peer, status: 'connecting' });
    }
    return client;
}

function resetClient(): void {
    const old = client;
    client = null;
    try {
        old?.close();
    } catch {
        /* ignore */
    }
}

/**
 * Drop a dead tunnel so the next request dials a fresh one. Safe to call at
 * any time: a healthy tunnel is left alone, and the renderer's own WebSocket
 * reconnect loops re-dial through the new client on their next attempt.
 */
export function reconnectE2E(): void {
    if (!isE2EActiveSync()) return;
    const s = client?.getState();
    if (s === 'ready' || s === 'connecting') return;
    resetClient();
    void getClient()
        .connect()
        .catch(() => {
            /* state is published through onStateChange */
        });
}

/** Ping the tunnel while the app is in the foreground; reconnect when it isn't. */
export function ensureE2EAlive(): void {
    if (!isE2EActiveSync()) return;
    if (!client) {
        void getClient()
            .connect()
            .catch(() => {});
        return;
    }
    reconnectE2E();
}

function isSentinel(url: URL): boolean {
    return url.host === E2E_SENTINEL_HOST;
}

function toURL(input: RequestInfo | URL): URL | null {
    try {
        if (input instanceof Request) return new URL(input.url);
        if (input instanceof URL) return input;
        const str = String(input);
        if (str.startsWith('/')) return new URL(str, E2E_SENTINEL_BASE);
        return new URL(str);
    } catch {
        return null;
    }
}

export function installE2EBridge(): void {
    if (installed) return;
    installed = true;
    RealWebSocket = window.WebSocket;

    onE2EConfigChange(() => resetClient());
    registerPhoneReconnect(reconnectE2E);

    // --- fetch ---
    const originalFetch = window.fetch.bind(window);
    window.fetch = async function e2eFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
        if (!isE2EActiveSync()) return originalFetch(input, init);
        const url = toURL(input);
        if (!url || !isSentinel(url)) return originalFetch(input, init);

        // Merge a Request object's own method/headers/body with any init.
        let path = url.pathname + url.search;
        let finalInit: RequestInit | undefined = init;
        if (input instanceof Request) {
            const body = input.method === 'GET' || input.method === 'HEAD' ? undefined : await input.clone().arrayBuffer();
            finalInit = { method: input.method, headers: input.headers, body, ...init };
            path = new URL(input.url).pathname + new URL(input.url).search;
        }
        const c = getClient();
        try {
            return await c.fetch(path, finalInit);
        } catch (error) {
            // A request the LAN road never carried (its handshake failed) goes
            // through the relay that replaced it.
            if (!directClients.has(c) || everReady.has(c) || c === client || finalInit?.signal?.aborted) throw error;
            return getClient().fetch(path, finalInit);
        }
    };

    // --- WebSocket ---
    const PatchedWebSocket = function (this: unknown, url: string | URL, protocols?: string | string[]) {
        const u = typeof url === 'string' ? toURL(url) : url instanceof URL ? url : null;
        if (u && isSentinel(u) && isE2EActiveSync()) {
            // Returning an object from a constructor replaces `this`, so the
            // renderer gets a WebSocket-compatible tunnel handle.
            return getClient().openWebSocket(u.pathname + u.search) as unknown as WebSocket;
        }
        return new RealWebSocket(url, protocols);
    } as unknown as typeof WebSocket;

    PatchedWebSocket.prototype = RealWebSocket.prototype;
    (PatchedWebSocket as unknown as Record<string, number>).CONNECTING = RealWebSocket.CONNECTING;
    (PatchedWebSocket as unknown as Record<string, number>).OPEN = RealWebSocket.OPEN;
    (PatchedWebSocket as unknown as Record<string, number>).CLOSING = RealWebSocket.CLOSING;
    (PatchedWebSocket as unknown as Record<string, number>).CLOSED = RealWebSocket.CLOSED;
    window.WebSocket = PatchedWebSocket;
}
