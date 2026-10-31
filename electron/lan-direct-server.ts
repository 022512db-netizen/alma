// LAN-direct endpoint for the phone's E2E tunnel.
//
// Speaks exactly the protocol the relay bridges to MobileRelayClient: one
// WebSocket at /__alma_e2e__, handshake JSON as text messages, AEAD frames as
// binary. The handshake authenticates with the pairing connect code, so this
// listener exposes nothing to a LAN peer without the code. The phone learns
// where to find it by asking GET /__alma_lan__ over the relay tunnel.

import { execFile } from 'child_process';
import fs from 'fs';
import http from 'http';
import os from 'os';
import type { Duplex } from 'stream';
import WebSocket, { WebSocketServer } from 'ws';
import { RelayE2EResponder } from './relay-e2e-responder';

export const LAN_DIRECT_PREFERRED_PORT = 23019;
const TUNNEL_PATH = '/__alma_e2e__';
const MAX_PAYLOAD = 64 * 1024 * 1024;
const MAX_CONNECTIONS = 16;
const PING_INTERVAL_MS = 20_000;
/** Same limit MobileRelayClient uses for E2E body chunks. */
const BACKPRESSURE_LIMIT = 256 * 1024;
/** "Try again later": over the connection cap. */
const CLOSE_TRY_AGAIN_LATER = 1013;

export interface LanCandidates {
    port: number;
    hosts: string[];
}

function isPrivateIPv4(address: string): boolean {
    const [a, b] = address.split('.').map(Number);
    if (a === 10) return true;
    if (a === 172) return b >= 16 && b <= 31;
    if (a === 192) return b === 168;
    return false;
}

/** `${hostname}.local` plus every private IPv4, en0 first. Recomputed per call: DHCP moves addresses. */
export function lanHosts(): string[] {
    const hosts: string[] = [];
    const name = os
        .hostname()
        .replace(/\.local\.?$/i, '')
        .split('.')[0];
    if (name) hosts.push(`${name}.local`);
    const interfaces = Object.entries(os.networkInterfaces()).sort(([a], [b]) => (a === 'en0' ? -1 : b === 'en0' ? 1 : 0));
    for (const [, addresses] of interfaces) {
        for (const info of addresses ?? []) {
            if (info.internal || info.family !== 'IPv4' || !isPrivateIPv4(info.address)) continue;
            if (!hosts.includes(info.address)) hosts.push(info.address);
        }
    }
    return hosts;
}

export type LinuxFirewall = 'ufw' | 'firewalld';

/** `ENABLED=yes` in ufw.conf: the file is world-readable, `ufw status` needs root. */
export function ufwEnabled(conf: string): boolean {
    return /^\s*ENABLED\s*=\s*"?yes"?\s*$/im.test(conf);
}

/**
 * A Linux firewall that drops inbound connections by default, which keeps the
 * phone's LAN probe from ever reaching our port: it falls back to the relay
 * on the same Wi-Fi. Only detected, never touched: opening a port needs root.
 */
export async function detectLinuxFirewall(): Promise<LinuxFirewall | null> {
    if (process.platform !== 'linux') return null;
    try {
        if (ufwEnabled(fs.readFileSync('/etc/ufw/ufw.conf', 'utf8'))) return 'ufw';
    } catch {
        /* no ufw */
    }
    const firewalld = await new Promise<boolean>(resolve =>
        execFile('systemctl', ['is-active', '--quiet', 'firewalld'], { timeout: 3000 }, error => resolve(!error))
    );
    return firewalld ? 'firewalld' : null;
}

export class LanDirectServer {
    private code: string;
    private localPort: number;
    private server: http.Server | null = null;
    private wss: WebSocketServer | null = null;
    private pingTimer: ReturnType<typeof setInterval> | null = null;
    private alive = new WeakSet<WebSocket>();
    private listeningPort: number | null = null;
    private firewallFound: LinuxFirewall | null = null;

    constructor(opts: { code: string; localPort: number }) {
        this.code = opts.code;
        this.localPort = opts.localPort;
    }

    get port(): number | null {
        return this.listeningPort;
    }

    /** The Linux firewall seen at start, which likely blocks the phone. */
    get firewall(): LinuxFirewall | null {
        return this.listeningPort === null ? null : this.firewallFound;
    }

    candidates(): LanCandidates | null {
        if (this.listeningPort === null) return null;
        return { port: this.listeningPort, hosts: lanHosts() };
    }

    async start(): Promise<void> {
        if (this.server) return;
        const server = http.createServer((_req, res) => {
            res.writeHead(404, { 'content-length': '0' });
            res.end();
        });
        const wss = new WebSocketServer({ noServer: true, maxPayload: MAX_PAYLOAD });
        server.on('upgrade', (req: http.IncomingMessage, socket: Duplex, head: Buffer) => {
            const path = (req.url || '').split('?')[0];
            if (path !== TUNNEL_PATH) {
                socket.destroy();
                return;
            }
            wss.handleUpgrade(req, socket, head, ws => this.onConnection(ws));
        });
        this.server = server;
        this.wss = wss;

        try {
            await this.listen(server, LAN_DIRECT_PREFERRED_PORT);
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code !== 'EADDRINUSE' || this.server !== server) {
                if (this.server === server) this.stop();
                throw error;
            }
            await this.listen(server, 0);
        }
        if (this.server !== server) {
            // stop() ran while we were binding.
            server.close();
            return;
        }
        const address = server.address();
        this.listeningPort = address && typeof address === 'object' ? address.port : null;

        this.pingTimer = setInterval(() => {
            for (const ws of wss.clients) {
                if (!this.alive.has(ws)) {
                    ws.terminate();
                    continue;
                }
                this.alive.delete(ws);
                ws.ping();
            }
        }, PING_INTERVAL_MS);
        this.pingTimer.unref?.();

        void detectLinuxFirewall().then(found => {
            if (this.server !== server) return;
            this.firewallFound = found;
            if (found) console.warn(`[LanDirect] ${found} is on; the phone reaches tcp/${this.listeningPort} only if it is allowed`);
        });
    }

    stop(): void {
        if (this.pingTimer) clearInterval(this.pingTimer);
        this.pingTimer = null;
        for (const ws of this.wss?.clients ?? []) ws.terminate();
        this.wss?.close();
        this.server?.close();
        this.wss = null;
        this.server = null;
        this.listeningPort = null;
    }

    private listen(server: http.Server, port: number): Promise<void> {
        return new Promise((resolve, reject) => {
            const onError = (error: Error) => {
                server.off('listening', onListening);
                reject(error);
            };
            const onListening = () => {
                server.off('error', onError);
                resolve();
            };
            server.once('error', onError);
            server.once('listening', onListening);
            server.listen(port, '0.0.0.0');
        });
    }

    private onConnection(ws: WebSocket): void {
        // wss.clients already includes this socket.
        if ((this.wss?.clients.size ?? 0) > MAX_CONNECTIONS) {
            ws.close(CLOSE_TRY_AGAIN_LATER, 'Too many connections');
            return;
        }
        this.alive.add(ws);
        ws.on('pong', () => this.alive.add(ws));

        const responder = new RelayE2EResponder({
            code: this.code,
            localPort: this.localPort,
            lan: () => this.candidates(),
            send: data => {
                if (ws.readyState !== WebSocket.OPEN) return;
                ws.send(typeof data === 'string' ? data : Buffer.from(data.buffer, data.byteOffset, data.byteLength), { binary: typeof data !== 'string' });
            },
            drain: async () => {
                while (ws.readyState === WebSocket.OPEN && ws.bufferedAmount > BACKPRESSURE_LIMIT) {
                    await new Promise(resolve => setTimeout(resolve, 10));
                }
            },
            onError: message => {
                console.error('[LanDirect] E2E tunnel error:', message);
                ws.close();
            },
        });
        ws.on('message', (data: WebSocket.RawData, isBinary: boolean) => {
            if (!isBinary) {
                responder.onMessage(data.toString());
                return;
            }
            const buffer = Array.isArray(data) ? Buffer.concat(data) : Buffer.isBuffer(data) ? data : Buffer.from(data);
            responder.onMessage(new Uint8Array(buffer.buffer, buffer.byteOffset, buffer.byteLength));
        });
        ws.on('close', () => responder.destroy());
        ws.on('error', () => responder.destroy());
    }
}
