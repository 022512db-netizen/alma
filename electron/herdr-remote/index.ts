// herdr on another computer, used from this desktop. Each remembered host
// (the same list the project-handoff window keeps) gets one HostTunnel, LAN
// direct or relay as it can. The renderer reaches a host through this
// desktop's own API server:
//
//   /api/herdr-remote/<token>/<host>/api/herdr/...   HTTP
//   /api/herdr-remote/<token>/<host>/ws/herdr...     WebSocket
//   /api/herdr-remote/<token>/<host>/ws/screen       the Mac's screen
//   /api/herdr-remote/<token>/<host>/ws/chrome       a tab of its Chrome (Remote Browser)
//   /api/herdr-remote/<token>/<host>/api/simulators  its iOS simulators and Android emulators (list, boot, shutdown)
//   /api/herdr-remote/<token>/<host>/ws/simulator/<id>  one simulator's screen and input
//
// The token is made per launch and only handed to this app's own windows
// over IPC: a phone paired with this desktop reaches the same API server
// through the relay, and must not hop from here onto another computer.
// Only herdr's paths, the screen and the simulators are forwarded.

import { randomBytes, timingSafeEqual } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { Readable } from 'node:stream';
import express, { type Application, type Request, type Response } from 'express';
import WebSocket from 'ws';
import { parseRemoteHandoffPairing } from '../../shared/lib/remoteHandoff';
import { RelayE2EClient } from '../../shared/lib/relayE2E/client';
import { getProxyNodeAgent } from '../network';
import { HostTunnel, candidateKey, currentNetwork, firstReachable, parseLanCandidates, type HostTunnelStatus, type LanCandidates } from './tunnel';

export const HERDR_REMOTE_PREFIX = '/api/herdr-remote/';
const IDLE_CLOSE_MS = 10 * 60_000;
const LOG_MAX_BYTES = 512 * 1024;

// ALMA_TEST_HERDR_REMOTE_TOKEN: the contract suite gives both servers one, to send a well-formed path.
const token = process.env.ALMA_TEST_HERDR_REMOTE_TOKEN || randomBytes(24).toString('base64url');

export function herdrRemoteToken(): string {
    return token;
}

function tokenMatches(candidate: string): boolean {
    const a = Buffer.from(candidate);
    const b = Buffer.from(token);
    return a.length === b.length && timingSafeEqual(a, b);
}

/** `<token>/<host><rest>` after the prefix; rest must be one of herdr's own paths. */
export function parseRemotePath(pathAndQuery: string): { host: string; rest: string } | null {
    if (!pathAndQuery.startsWith(HERDR_REMOTE_PREFIX)) return null;
    const tail = pathAndQuery.slice(HERDR_REMOTE_PREFIX.length);
    const m = /^([A-Za-z0-9_-]+)\/([a-f0-9]{16})(\/.*)$/.exec(tail);
    if (!m || !tokenMatches(m[1])) return null;
    const rest = m[3];
    const pathname = rest.split('?')[0];
    // Decoded and normalised the way the host's router will see it.
    let decoded: string;
    try {
        decoded = decodeURIComponent(pathname);
    } catch {
        return null;
    }
    if (decoded.includes('..') || decoded.includes('\\')) return null;
    const allowed =
        /^\/api\/herdr\/[^/]/.test(decoded) ||
        /^\/ws\/herdr(\/[a-z]+)?$/.test(decoded) ||
        decoded === '/api/health' || // whether it has a desktop to show
        decoded === '/ws/screen' ||
        decoded === '/ws/chrome' ||
        /^\/api\/simulators(\/([A-Fa-f0-9-]{36}|android:[A-Za-z0-9._-]{1,128})\/(boot|shutdown))?$/.test(decoded) ||
        /^\/ws\/simulator\/([A-Fa-f0-9-]{36}|android:[A-Za-z0-9._-]{1,128})$/.test(decoded);
    if (!allowed) return null;
    return { host: m[2], rest };
}

interface Config {
    /** The pairing link of a remembered host. */
    resolveLink(id: string): string;
    dataDir: string;
    onStatus?(id: string, status: HostTunnelStatus): void;
}

let config: Config | null = null;
const tunnels = new Map<string, HostTunnel>();
let sweeper: ReturnType<typeof setInterval> | null = null;

export function configureHerdrRemote(next: Config): void {
    config = next;
    if (!sweeper) {
        sweeper = setInterval(() => {
            for (const [id, tunnel] of tunnels) {
                if (tunnel.openSockets === 0 && Date.now() - tunnel.lastUsed > IDLE_CLOSE_MS) {
                    tunnel.close();
                    tunnels.delete(id);
                }
            }
        }, 60_000);
        sweeper.unref?.();
    }
}

/**
 * The tunnels' story, kept in userData/logs/herdr-remote.log as well as the
 * console: a host stuck on "Connecting…" is diagnosed after the fact, from a
 * packaged app whose console nobody sees.
 */
function writeLog(line: string): void {
    console.log(line);
    if (!config) return;
    const dir = path.join(config.dataDir, 'logs');
    const file = path.join(dir, 'herdr-remote.log');
    try {
        fs.mkdirSync(dir, { recursive: true });
        if ((fs.statSync(file, { throwIfNoEntry: false })?.size ?? 0) > LOG_MAX_BYTES) fs.renameSync(file, `${file}.1`);
        fs.appendFileSync(file, `${new Date().toISOString()} ${line}\n`);
    } catch {
        /* the console still has it */
    }
}

function candidateStore(code: string): { load(): LanCandidates | null; save(c: LanCandidates | null): void } {
    const file = () => path.join(config!.dataDir, 'herdr-remote-lan.json');
    const key = candidateKey(code);
    const read = (): Record<string, unknown> => {
        try {
            const parsed: unknown = JSON.parse(fs.readFileSync(file(), 'utf8'));
            return parsed && typeof parsed === 'object' ? (parsed as Record<string, unknown>) : {};
        } catch {
            return {};
        }
    };
    let cached: LanCandidates | null | undefined;
    return {
        load: () => (cached === undefined ? (cached = parseLanCandidates(read()[key])) : cached),
        save: c => {
            if (JSON.stringify(c) === JSON.stringify(cached ?? null)) return;
            cached = c;
            const all = read();
            if (c) all[key] = c;
            else delete all[key];
            try {
                fs.mkdirSync(config!.dataDir, { recursive: true });
                fs.writeFileSync(file(), JSON.stringify(all), { mode: 0o600 });
            } catch {
                /* only this run remembers */
            }
        },
    };
}

export function makeHostTunnel(link: string, label: string): HostTunnel {
    const pairing = parseRemoteHandoffPairing(link);
    if (!pairing) throw new Error('Not an end-to-end encrypted Alma pairing link.');
    const candidates = candidateStore(pairing.code);
    return new HostTunnel({
        makeClient: ({ directUrl, connectTimeoutMs, onStateChange }) => {
            const target = directUrl ?? pairing.relayOrigin;
            // The relay goes out like every other request (a proxied machine
            // never connects otherwise); the LAN road never does.
            const agent = directUrl ? undefined : getProxyNodeAgent(target);
            class ProxiedWebSocket extends WebSocket {
                constructor(url: string) {
                    super(url, { maxPayload: 256 * 1024 * 1024, ...(agent ? { agent } : {}) });
                }
            }
            return new RelayE2EClient({
                serverUrl: pairing.relayOrigin,
                code: pairing.code,
                directUrl,
                connectTimeoutMs,
                WebSocketImpl: ProxiedWebSocket as unknown as NonNullable<ConstructorParameters<typeof RelayE2EClient>[0]['WebSocketImpl']>,
                onStateChange,
            });
        },
        probe: firstReachable,
        network: currentNetwork,
        loadCandidates: candidates.load,
        saveCandidates: candidates.save,
        log: message => writeLog(`[herdr-remote ${label}] ${message}`),
    });
}

function tunnelFor(id: string): HostTunnel {
    const existing = tunnels.get(id);
    if (existing) return existing;
    if (!config) throw new Error('Remote herdr is not available');
    const tunnel = makeHostTunnel(config.resolveLink(id), id.slice(0, 6));
    // A tunnel replaced by herdrRemoteReconnect no longer speaks for the host.
    tunnel.onStatus(status => tunnels.get(id) === tunnel && config?.onStatus?.(id, status));
    tunnels.set(id, tunnel);
    return tunnel;
}

export function herdrRemoteStatus(id: string): HostTunnelStatus {
    return tunnels.get(id)?.getStatus() ?? { state: 'idle', route: null, switching: false };
}

/** Dial now (the page opened); the answer is in the status events. */
export function herdrRemoteConnect(id: string): void {
    void tunnelFor(id)
        .connect()
        .catch(() => {});
}

/**
 * Start the host's tunnel over from nothing, as a relaunch would: the old one
 * closes (its sockets close and their owners redial onto the new one).
 */
export function herdrRemoteReconnect(id: string): void {
    const old = tunnels.get(id);
    tunnels.delete(id);
    if (old) {
        writeLog(`[herdr-remote ${id.slice(0, 6)}] reconnect: starting the tunnel over (was ${old.getStatus().state})`);
        old.close();
    }
    herdrRemoteConnect(id);
}

/** The computer woke from sleep. */
export function herdrRemoteWake(): void {
    for (const tunnel of tunnels.values()) tunnel.wake();
}

export function herdrRemoteForget(id: string): void {
    tunnels.get(id)?.close();
    tunnels.delete(id);
}

const HOP_HEADERS = new Set([
    'connection',
    'keep-alive',
    'transfer-encoding',
    'content-encoding',
    'content-length',
    'host',
    'upgrade',
    'origin',
    'referer',
    'cookie',
]);

export function registerHerdrRemoteRoutes(app: Application): void {
    app.use(HERDR_REMOTE_PREFIX, express.raw({ type: () => true, limit: '30mb' }), async (req: Request, res: Response) => {
        const target = parseRemotePath(req.originalUrl);
        if (!target) return res.status(404).json({ error: { code: 'not_found', message: 'unknown remote path' } });
        let tunnel: HostTunnel;
        try {
            tunnel = tunnelFor(target.host);
        } catch (err) {
            return res.status(404).json({ error: { code: 'unknown_host', message: err instanceof Error ? err.message : String(err) } });
        }
        const headers: Record<string, string> = {};
        for (const [k, v] of Object.entries(req.headers)) {
            if (typeof v === 'string' && !HOP_HEADERS.has(k)) headers[k] = v;
        }
        let body: Buffer | string | undefined;
        if (req.method !== 'GET' && req.method !== 'HEAD') {
            // The app's JSON parser may have run first.
            if (Buffer.isBuffer(req.body)) body = req.body;
            else if (req.body !== undefined && req.body !== null && typeof req.body === 'object') body = JSON.stringify(req.body);
        }
        const abort = new AbortController();
        res.on('close', () => {
            if (!res.writableFinished) abort.abort();
        });
        try {
            const upstream = await tunnel.fetch(target.rest, { method: req.method, headers, body: body as BodyInit | undefined, signal: abort.signal });
            res.status(upstream.status);
            upstream.headers.forEach((value, key) => {
                if (!HOP_HEADERS.has(key)) res.setHeader(key, value);
            });
            if (!upstream.body) return res.end();
            Readable.fromWeb(upstream.body as import('node:stream/web').ReadableStream)
                .on('error', () => res.destroy())
                .pipe(res);
        } catch (err) {
            if (abort.signal.aborted || res.headersSent) return res.destroy();
            res.status(502).json({ error: { code: 'host_unreachable', message: err instanceof Error ? err.message : String(err) } });
        }
    });
}

/** Close codes a server may send; anything else (1006 from a dropped tunnel) becomes 4000. */
function forwardableCode(code: number): number {
    if (code === 1000 || code === 1001 || (code >= 1011 && code <= 1014) || (code >= 3000 && code <= 4999)) return code;
    return 4000;
}

/** Bridges a renderer socket onto the host's; false for any other path. */
export function handleHerdrRemoteSocket(ws: WebSocket, url: URL): boolean {
    if (!url.pathname.startsWith(HERDR_REMOTE_PREFIX)) return false;
    const target = parseRemotePath(url.pathname + url.search);
    if (!target) {
        ws.close(4404, 'unknown remote path');
        return true;
    }
    let tunnel: HostTunnel;
    try {
        tunnel = tunnelFor(target.host);
    } catch {
        ws.close(4404, 'unknown host');
        return true;
    }
    tunnel.openSockets++;
    let remote: Awaited<ReturnType<HostTunnel['openWebSocket']>> | null = null;
    let closed = false;
    const outbox: (string | Buffer)[] = [];
    const finish = () => {
        if (closed) return;
        closed = true;
        tunnel.openSockets--;
        tunnel.lastUsed = Date.now();
    };
    ws.on('message', (data: WebSocket.RawData, isBinary: boolean) => {
        const frame = isBinary ? (Array.isArray(data) ? Buffer.concat(data) : Buffer.isBuffer(data) ? data : Buffer.from(data)) : data.toString();
        if (remote && remote.readyState === 1) remote.send(frame);
        else outbox.push(frame);
    });
    ws.on('close', () => {
        finish();
        try {
            remote?.close();
        } catch {
            /* already closed */
        }
    });
    tunnel.openWebSocket(target.rest).then(
        socket => {
            remote = socket;
            if (closed) return socket.close();
            socket.onopen = () => {
                for (const frame of outbox.splice(0)) socket.send(frame);
            };
            socket.onmessage = ev => {
                if (ws.readyState !== ws.OPEN) return;
                const data = ev.data;
                if (typeof data === 'string') ws.send(data);
                else if (data instanceof ArrayBuffer) ws.send(Buffer.from(data));
            };
            socket.onclose = ev => {
                const { code, reason } = (ev ?? {}) as { code?: number; reason?: string };
                if (ws.readyState === ws.OPEN || ws.readyState === ws.CONNECTING) ws.close(forwardableCode(code ?? 1006), String(reason ?? '').slice(0, 120));
                finish();
            };
            socket.onerror = () => {};
        },
        err => {
            if (ws.readyState === ws.OPEN) ws.close(4000, String(err instanceof Error ? err.message : err).slice(0, 120));
            finish();
        }
    );
    return true;
}
