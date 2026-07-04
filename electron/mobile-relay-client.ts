// Mobile Relay client — the desktop side of the Alma mobile relay tunnel.
//
// Dials OUT to a self-hosted relay server (relay-server/ in this repo) over
// WebSocket and registers with sha256(connectCode). The relay then forwards
// HTTP requests, SSE streams, and WebSocket connections from the mobile app
// to the local Express API server (127.0.0.1:<port>) through this socket, so
// the desktop needs no open inbound ports.
//
// Wire protocol: see relay-server/index.mjs — this file is its mirror image.

import { createHash, randomBytes } from 'crypto';
import WebSocket from 'ws';

export interface MobileRelayConfig {
    /** Relay server base URL, e.g. https://relay.example.com */
    serverUrl: string;
    /** The 256-bit base64url secret the phone embeds in its base URL */
    connectCode: string;
    /** Optional shared secret required by the relay to register */
    registrationKey?: string;
    /** Local Express API port to proxy to */
    localPort: number;
    /** Shown in relay logs */
    deviceName?: string;
}

export type MobileRelayState = 'stopped' | 'connecting' | 'connected' | 'error';

export interface MobileRelayStatus {
    state: MobileRelayState;
    lastError: string | null;
    connectedAt: number | null;
}

const RECONNECT_MIN_MS = 1_000;
const RECONNECT_MAX_MS = 30_000;
const CHUNK_SIZE = 256 * 1024;
const BACKPRESSURE_LIMIT = 16 * 1024 * 1024;

export class MobileRelayClient {
    private config: MobileRelayConfig;
    private ws: WebSocket | null = null;
    private state: MobileRelayState = 'stopped';
    private lastError: string | null = null;
    private connectedAt: number | null = null;
    private stopped = true;
    private reconnectTimer: NodeJS.Timeout | null = null;
    private reconnectDelay = RECONNECT_MIN_MS;
    private httpAborts = new Map<string, AbortController>();
    private localSockets = new Map<string, WebSocket>();

    constructor(config: MobileRelayConfig) {
        this.config = config;
    }

    getStatus(): MobileRelayStatus {
        return { state: this.state, lastError: this.lastError, connectedAt: this.connectedAt };
    }

    start(): void {
        this.stopped = false;
        this.connect();
    }

    stop(): void {
        this.stopped = true;
        if (this.reconnectTimer) {
            clearTimeout(this.reconnectTimer);
            this.reconnectTimer = null;
        }
        this.teardownTunnels();
        if (this.ws) {
            try {
                this.ws.close(1000, 'Relay disabled');
            } catch {
                /* ignore */
            }
            this.ws = null;
        }
        this.state = 'stopped';
        this.connectedAt = null;
    }

    private connect(): void {
        if (this.stopped) return;
        this.state = 'connecting';

        const base = this.config.serverUrl.replace(/\/+$/, '').replace(/^http/, 'ws');
        const tokenHash = createHash('sha256').update(this.config.connectCode).digest('hex');
        let ws: WebSocket;
        try {
            // ?th= lets path-routed relays (the Cloudflare Workers edition)
            // pick the right tunnel before the register frame arrives. The
            // Node edition ignores it.
            ws = new WebSocket(`${base}/agent?th=${tokenHash}`, { maxPayload: 256 * 1024 * 1024 });
        } catch (error) {
            this.onDisconnect(error instanceof Error ? error.message : String(error));
            return;
        }
        this.ws = ws;

        ws.on('open', () => {
            this.send({
                t: 'register',
                tokenHash,
                name: this.config.deviceName || 'Alma Desktop',
                key: this.config.registrationKey || undefined,
            });
        });

        ws.on('message', data => {
            let frame: Record<string, unknown>;
            try {
                frame = JSON.parse(data.toString());
            } catch {
                return;
            }
            this.handleFrame(frame as { t: string } & Record<string, unknown>);
        });

        ws.on('close', (code, reason) => {
            if (this.ws !== ws) return;
            this.ws = null;
            this.onDisconnect(code === 1000 ? null : `Relay connection closed (${code}${reason?.length ? `: ${reason}` : ''})`);
        });

        ws.on('error', error => {
            this.lastError = error instanceof Error ? error.message : String(error);
        });
    }

    private onDisconnect(error: string | null): void {
        this.teardownTunnels();
        this.connectedAt = null;
        if (error) {
            this.lastError = error;
            this.state = 'error';
        }
        if (this.stopped) {
            this.state = 'stopped';
            return;
        }
        if (this.state !== 'error') this.state = 'connecting';
        this.reconnectTimer = setTimeout(() => {
            this.reconnectTimer = null;
            this.connect();
        }, this.reconnectDelay);
        this.reconnectDelay = Math.min(this.reconnectDelay * 2, RECONNECT_MAX_MS);
    }

    private teardownTunnels(): void {
        for (const controller of this.httpAborts.values()) controller.abort();
        this.httpAborts.clear();
        for (const socket of this.localSockets.values()) {
            try {
                socket.close();
            } catch {
                /* ignore */
            }
        }
        this.localSockets.clear();
    }

    private send(frame: Record<string, unknown>): void {
        if (this.ws && this.ws.readyState === WebSocket.OPEN) {
            this.ws.send(JSON.stringify(frame));
        }
    }

    private async waitForDrain(): Promise<void> {
        while (this.ws && this.ws.readyState === WebSocket.OPEN && this.ws.bufferedAmount > BACKPRESSURE_LIMIT) {
            await new Promise(resolve => setTimeout(resolve, 50));
        }
    }

    private handleFrame(frame: { t: string } & Record<string, unknown>): void {
        switch (frame.t) {
            case 'registered':
                this.state = 'connected';
                this.lastError = null;
                this.connectedAt = Date.now();
                this.reconnectDelay = RECONNECT_MIN_MS;
                console.log('[MobileRelay] Connected to relay server');
                break;
            case 'error':
                this.lastError = String(frame.message || 'Relay error');
                this.state = 'error';
                console.error('[MobileRelay] Relay rejected connection:', this.lastError);
                break;
            case 'hreq':
                void this.handleHttpRequest(frame as unknown as { id: string; method: string; path: string; headers: Record<string, string>; b?: string });
                break;
            case 'hcancel': {
                const controller = this.httpAborts.get(String(frame.id));
                if (controller) {
                    this.httpAborts.delete(String(frame.id));
                    controller.abort();
                }
                break;
            }
            case 'wopen':
                this.handleSocketOpen(String(frame.id), String(frame.path || '/'));
                break;
            case 'wmsg': {
                const socket = this.localSockets.get(String(frame.id));
                if (!socket || socket.readyState !== WebSocket.OPEN) return;
                if (typeof frame.s === 'string') socket.send(frame.s);
                else if (typeof frame.b === 'string') socket.send(Buffer.from(frame.b, 'base64'));
                break;
            }
            case 'wclose': {
                const socket = this.localSockets.get(String(frame.id));
                if (!socket) return;
                this.localSockets.delete(String(frame.id));
                try {
                    socket.close();
                } catch {
                    /* ignore */
                }
                break;
            }
        }
    }

    private async handleHttpRequest(req: { id: string; method: string; path: string; headers: Record<string, string>; b?: string }): Promise<void> {
        const { id } = req;
        const controller = new AbortController();
        this.httpAborts.set(id, controller);

        try {
            const headers: Record<string, string> = {};
            for (const [key, value] of Object.entries(req.headers || {})) {
                const k = key.toLowerCase();
                if (k === 'host' || k === 'connection' || k === 'content-length' || k === 'accept-encoding') continue;
                if (typeof value === 'string') headers[k] = value;
            }
            // Identity keeps the backend's content-length valid end-to-end.
            headers['accept-encoding'] = 'identity';

            const method = (req.method || 'GET').toUpperCase();
            const body = req.b && method !== 'GET' && method !== 'HEAD' ? Buffer.from(req.b, 'base64') : undefined;

            const response = await fetch(`http://127.0.0.1:${this.config.localPort}${req.path}`, {
                method,
                headers,
                body,
                signal: controller.signal,
                redirect: 'manual',
            });

            const resHeaders: Record<string, string> = {};
            response.headers.forEach((value, key) => {
                const k = key.toLowerCase();
                if (k === 'connection' || k === 'keep-alive' || k === 'transfer-encoding') return;
                resHeaders[k] = value;
            });

            this.send({ t: 'hres', id, status: response.status, headers: resHeaders });

            if (response.body) {
                const reader = response.body.getReader();
                for (;;) {
                    const { done, value } = await reader.read();
                    if (done) break;
                    if (!this.httpAborts.has(id)) return; // cancelled mid-stream
                    for (let offset = 0; offset < value.length; offset += CHUNK_SIZE) {
                        await this.waitForDrain();
                        this.send({ t: 'hchunk', id, b: Buffer.from(value.subarray(offset, offset + CHUNK_SIZE)).toString('base64') });
                    }
                }
            }
            this.send({ t: 'hend', id });
        } catch (error) {
            if (!controller.signal.aborted) {
                this.send({ t: 'herr', id, message: error instanceof Error ? error.message : String(error) });
            }
        } finally {
            this.httpAborts.delete(id);
        }
    }

    private handleSocketOpen(id: string, path: string): void {
        let socket: WebSocket;
        try {
            socket = new WebSocket(`ws://127.0.0.1:${this.config.localPort}${path}`);
        } catch (error) {
            this.send({ t: 'werr', id, message: error instanceof Error ? error.message : String(error) });
            return;
        }
        this.localSockets.set(id, socket);

        socket.on('open', () => {
            this.send({ t: 'wopened', id });
        });

        socket.on('message', (data, isBinary) => {
            if (isBinary) {
                this.send({ t: 'wmsg', id, b: Buffer.isBuffer(data) ? data.toString('base64') : Buffer.from(data as ArrayBuffer).toString('base64') });
            } else {
                this.send({ t: 'wmsg', id, s: data.toString() });
            }
        });

        socket.on('close', (code, reason) => {
            if (this.localSockets.has(id)) {
                this.localSockets.delete(id);
                this.send({ t: 'wclose', id, code, reason: reason?.toString() });
            }
        });

        socket.on('error', error => {
            if (this.localSockets.has(id) && socket.readyState === WebSocket.CONNECTING) {
                this.localSockets.delete(id);
                this.send({ t: 'werr', id, message: error instanceof Error ? error.message : String(error) });
            }
        });
    }
}

/** Generate a new 256-bit connect code (base64url, 43 chars). */
export function generateConnectCode(): string {
    return randomBytes(32).toString('base64url');
}
