// Desktop-side (responder) of the relay E2E channel.
//
// One responder per encrypted tunnel socket. It completes the authenticated
// handshake, then decrypts the phone's inner frames and proxies them to the
// local Express API on 127.0.0.1:<port> — the same request/response and
// WebSocket multiplexing the relay does in the clear, but here it happens
// end-to-end so the relay only ever sees ciphertext.
//
// Transport: `send`/`onMessage` carry Uint8Array (AEAD data) or string
// (handshake JSON). MobileRelayClient wraps these into the relay's `wmsg`
// frames on the bridged tunnel socket.

import WebSocket from 'ws';
import { E2ESession } from '../src/lib/relayE2E/session';
import { HANDOFF_APPROVAL_WS_PATH } from '../src/lib/handoffApprovals';
import { handleHandoffApprovalRequest } from './handoffApprovalEndpoint';
import { subscribeToolApprovals } from './tool-approval';
import { HANDOFF_QUESTION_WS_PATH } from '../src/lib/handoffQuestions';
import { handleHandoffQuestionRequest } from './handoffQuestionEndpoint';
import { subscribeUserQuestions } from './user-question';

/**
 * Response bodies go to the phone in frames this big. The phone tears the
 * tunnel down when no frame arrives within 10 s of a heartbeat ping, and a
 * frame only counts once it has fully arrived, so a 256 KB frame (~350 KB
 * sealed) on a slow cellular downlink killed the tunnel halfway through a long
 * thread's history (Discord report). Small frames keep proving progress.
 */
const CHUNK_SIZE = 32 * 1024;
/** Answered here, not proxied: the LAN-direct candidates ({ port, hosts } or null). See lan-direct-server.ts. */
const LAN_INFO_PATH = '/__alma_lan__';

/** An inner `hreq`; the session has already turned a base64 body into bytes. */
interface HttpRequestFrame {
    id: string;
    method: string;
    path: string;
    headers: Record<string, string>;
    b?: Uint8Array;
}

export class RelayE2EResponder {
    private session: E2ESession;
    private localPort: number;
    private httpAborts = new Map<string, AbortController>();
    private localSockets = new Map<string, WebSocket>();
    private approvalSockets = new Map<string, () => void>();
    private destroyed = false;
    private drain: () => Promise<void>;
    private lan: (() => { port: number; hosts: string[] } | null) | undefined;

    constructor(opts: {
        code: string;
        localPort: number;
        send: (data: Uint8Array | string) => void;
        /** Resolves once the relay socket has room; body chunks wait on it. */
        drain?: () => Promise<void>;
        onError?: (message: string) => void;
        /** Where the phone can reach this desktop directly on the LAN (served at GET /__alma_lan__). */
        lan?: () => { port: number; hosts: string[] } | null;
    }) {
        this.localPort = opts.localPort;
        this.drain = opts.drain ?? (() => Promise.resolve());
        this.lan = opts.lan;
        this.session = new E2ESession({
            role: 'responder',
            code: opts.code,
            send: opts.send,
            onReady: () => {},
            onFrame: frame => this.onInnerFrame(frame),
            onError: message => {
                opts.onError?.(message);
                this.destroy();
            },
        });
    }

    onMessage(data: Uint8Array | string): void {
        void this.session.onMessage(data);
    }

    destroy(): void {
        if (this.destroyed) return;
        this.destroyed = true;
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
        for (const unsubscribe of this.approvalSockets.values()) unsubscribe();
        this.approvalSockets.clear();
    }

    private send(frame: Record<string, unknown>): void {
        if (!this.destroyed) void this.session.sendFrame(frame);
    }

    private onInnerFrame(frame: { t?: string } & Record<string, unknown>): void {
        switch (frame.t) {
            case 'hreq':
                void this.proxyHttp(frame as unknown as HttpRequestFrame);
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
                this.proxyWsOpen(String(frame.id), String(frame.path || '/'));
                break;
            case 'wmsg': {
                const socket = this.localSockets.get(String(frame.id));
                if (!socket || socket.readyState !== WebSocket.OPEN) return;
                if (typeof frame.s === 'string') socket.send(frame.s);
                else if (frame.b instanceof Uint8Array) socket.send(frame.b);
                break;
            }
            case 'wclose': {
                const unsubscribe = this.approvalSockets.get(String(frame.id));
                if (unsubscribe) {
                    unsubscribe();
                    this.approvalSockets.delete(String(frame.id));
                    break;
                }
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

    private async proxyHttp(req: HttpRequestFrame): Promise<void> {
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
            headers['accept-encoding'] = 'identity';

            const method = (req.method || 'GET').toUpperCase();
            const body = req.b instanceof Uint8Array && method !== 'GET' && method !== 'HEAD' ? Buffer.from(req.b) : undefined;

            const isLanQuery = method === 'GET' && (req.path || '').split('?')[0] === LAN_INFO_PATH;
            const response =
                (isLanQuery ? new Response(JSON.stringify(this.lan?.() ?? null), { headers: { 'content-type': 'application/json' } }) : undefined) ??
                handleHandoffApprovalRequest(req.path, method, body) ??
                handleHandoffQuestionRequest(req.path, method, body) ??
                (await fetch(`http://127.0.0.1:${this.localPort}${req.path}`, {
                    method,
                    headers,
                    body,
                    signal: controller.signal,
                    redirect: 'manual',
                }));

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
                    if (!this.httpAborts.has(id)) return;
                    for (let offset = 0; offset < value.length; offset += CHUNK_SIZE) {
                        // Wait for room before each chunk: the sealed frames
                        // of other responses (a snapshot, a screen read) then
                        // queue behind at most a few chunks of this body, not
                        // all of it, and a slow uplink can't buffer megabytes.
                        await this.drain();
                        if (this.destroyed || !this.httpAborts.has(id)) return;
                        await this.session.sendFrame({ t: 'hchunk', id, b: value.subarray(offset, offset + CHUNK_SIZE) });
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

    private proxyWsOpen(id: string, path: string): void {
        if (path === HANDOFF_APPROVAL_WS_PATH || path === HANDOFF_QUESTION_WS_PATH) {
            this.approvalSockets.get(id)?.();
            const notify = (event: unknown) => this.send({ t: 'wmsg', id, s: JSON.stringify(event) });
            this.approvalSockets.set(id, path === HANDOFF_APPROVAL_WS_PATH ? subscribeToolApprovals(notify) : subscribeUserQuestions(notify));
            this.send({ t: 'wopened', id });
            return;
        }
        let socket: WebSocket;
        try {
            socket = new WebSocket(`ws://127.0.0.1:${this.localPort}${path}`);
        } catch (error) {
            this.send({ t: 'werr', id, message: error instanceof Error ? error.message : String(error) });
            return;
        }
        this.localSockets.set(id, socket);

        socket.on('open', () => this.send({ t: 'wopened', id }));
        socket.on('message', (data, isBinary) => {
            if (isBinary) {
                const bytes = Array.isArray(data) ? Buffer.concat(data) : Buffer.isBuffer(data) ? data : Buffer.from(data);
                this.send({ t: 'wmsg', id, b: bytes });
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
