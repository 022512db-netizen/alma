import fs from 'fs';
import net from 'net';
import os from 'os';
import path from 'path';
import { HerdrRpcError, ipcPath, socketPresent } from './client';

/**
 * herdr-core's socket API, which the new Herdr.app runs on (`hc`): JSON-RPC
 * 2.0, one message per line, or binary frames after `hello` asks for them.
 * Like the old herdr client, every call dials afresh and an event
 * subscription keeps its connection open.
 */

/**
 * Where a herdr-core session listens, the way `hc` works it out:
 * `HC_SOCKET`, the `socket` in herdr-core's config.toml, then
 * `$XDG_RUNTIME_DIR/herdr-core`, then the state directory (`XDG_STATE_HOME`,
 * else `~/.local/state`), each holding a folder per session with
 * `<session>.sock` in it. A session Alma has no name for (Herdr.app started
 * with its own `HC_SESSION`) is found by looking in those folders, after the
 * named ones.
 */
export function herdrCoreSocketCandidates(
    envs: NodeJS.ProcessEnv[],
    platform: NodeJS.Platform = process.platform,
    listPipes: () => string[] = windowsPipes
): string[] {
    const out: string[] = [];
    const roots: string[] = [];
    if (platform === 'win32') {
        // hc on Windows listens on \\.\pipe\herdr-core-<user>-<session>.sock
        // and keeps its state in %LOCALAPPDATA%\herdr-core\<session>.
        const pipes = listPipes().filter(name => /^herdr-core-.+\.sock$/i.test(name) && !/\.holder\./i.test(name));
        const sessions: string[] = [];
        for (const env of envs) {
            if (env.HC_SOCKET) out.push(env.HC_SOCKET);
            const configured = configuredSocket(env);
            if (configured) out.push(configured);
            const user = env.USERNAME || safeUsername();
            const session = env.HC_SESSION && /^[\w.-]+$/.test(env.HC_SESSION) ? env.HC_SESSION : 'default';
            sessions.push(session);
            if (user) out.push(`\\\\.\\pipe\\herdr-core-${user}-${session}.sock`);
        }
        const rank = (name: string) => {
            const i = sessions.findIndex(session => name.toLowerCase().endsWith(`-${session.toLowerCase()}.sock`));
            return i >= 0 ? i : name.toLowerCase().endsWith('-default.sock') ? sessions.length : sessions.length + 1;
        };
        out.push(...[...pipes].sort((a, b) => rank(a) - rank(b)).map(name => `\\\\.\\pipe\\${name}`));
        return [...new Set(out)];
    }
    for (const env of envs) {
        if (env.HC_SOCKET) out.push(env.HC_SOCKET);
        const configured = configuredSocket(env);
        if (configured) out.push(configured);
        const session = env.HC_SESSION && /^[\w.-]+$/.test(env.HC_SESSION) ? env.HC_SESSION : 'default';
        for (const base of [env.XDG_RUNTIME_DIR, env.XDG_STATE_HOME]) {
            if (!base) continue;
            roots.push(path.join(base, 'herdr-core'));
            out.push(path.join(base, 'herdr-core', session, `${session}.sock`));
            // hc on Linux (0.1.19) listens in the runtime dir itself: $XDG_RUNTIME_DIR/herdr-core/<session>.sock.
            out.push(path.join(base, 'herdr-core', `${session}.sock`));
        }
    }
    const stateRoot = path.join(os.homedir(), '.local', 'state', 'herdr-core');
    roots.push(stateRoot);
    out.push(path.join(stateRoot, 'default', 'default.sock'));
    for (const root of roots) out.push(...sessionSockets(root));
    return [...new Set(out)];
}

/** The named pipes open on this Windows machine. */
function windowsPipes(): string[] {
    try {
        return fs.readdirSync('\\\\.\\pipe\\');
    } catch {
        return [];
    }
}

function safeUsername(): string {
    try {
        return os.userInfo().username;
    } catch {
        return '';
    }
}

/** `socket = "…"` from herdr-core's config.toml, if it sets one. */
function configuredSocket(env: NodeJS.ProcessEnv): string | null {
    const dir = env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, 'herdr-core') : path.join(os.homedir(), '.config', 'herdr-core');
    let text: string;
    try {
        text = fs.readFileSync(path.join(dir, 'config.toml'), 'utf8');
    } catch {
        return null;
    }
    const m = /^\s*socket\s*=\s*["']([^"']+)["']/m.exec(text);
    if (!m) return null;
    return m[1].startsWith('~/') ? path.join(os.homedir(), m[1].slice(2)) : m[1];
}

/** `<root>/<session>/<session>.sock` for every session folder that has one. */
function sessionSockets(root: string): string[] {
    try {
        const entries = fs.readdirSync(root, { withFileTypes: true });
        return [
            ...entries.filter(d => d.isDirectory()).map(d => path.join(root, d.name, `${d.name}.sock`)),
            // <root>/<session>.sock, as hc lays out $XDG_RUNTIME_DIR on Linux.
            ...entries.filter(d => !d.isDirectory() && d.name.endsWith('.sock') && !d.name.includes('.holder.')).map(d => path.join(root, d.name)),
        ].filter(p => socketPresent(p));
    } catch {
        return [];
    }
}

const MAX_LINE = 64 * 1024 * 1024;

/** A frame: channel (u32 LE), type, payload length (u32 LE), payload. */
const FRAME_DATA = 0;
const FRAME_CLOSE = 2;
const HEADER = 9;
/** What herdr-core writes right after an attach's redraw (its win32-input-mode report, `h` or `l`). */
const PAINT_END = Buffer.from('\x1b[?9001');
/** How long a redraw without that marker may run once it has started. */
const PAINT_CAP_MS = 150;

export function encodeFrame(channel: number, type: number, payload: Buffer): Buffer {
    const head = Buffer.alloc(HEADER);
    head.writeUInt32LE(channel, 0);
    head.writeUInt8(type, 4);
    head.writeUInt32LE(payload.length, 5);
    return Buffer.concat([head, payload]);
}

/** Splits whole frames off the front of `buf`; the rest waits for more bytes. */
export function decodeFrames(buf: Buffer): { frames: { channel: number; type: number; payload: Buffer }[]; rest: Buffer } {
    const frames: { channel: number; type: number; payload: Buffer }[] = [];
    let at = 0;
    while (buf.length - at >= HEADER) {
        const len = buf.readUInt32LE(at + 5);
        if (buf.length - at - HEADER < len) break;
        frames.push({ channel: buf.readUInt32LE(at), type: buf.readUInt8(at + 4), payload: buf.subarray(at + HEADER, at + HEADER + len) });
        at += HEADER + len;
    }
    return { frames, rest: buf.subarray(at) };
}

function rpcError(error: { message?: string; data?: { kind?: string } }): HerdrRpcError {
    return new HerdrRpcError(error.data?.kind ?? 'error', error.message ?? 'herdr-core error');
}

export class HerdrCoreClient {
    private seq = 0;

    /** The socket in use: the first candidate herdr-core answered on. */
    socket: string;

    constructor(readonly sockets: () => string[]) {
        this.socket = sockets()[0] ?? herdrCoreSocketCandidates([process.env])[0];
    }

    /** One request, one answer. `timeoutMs` bounds the whole exchange. */
    call(method: string, params: unknown = {}, timeoutMs = 10_000): Promise<unknown> {
        return new Promise((resolve, reject) => {
            const conn = net.createConnection(ipcPath(this.socket));
            let buf = '';
            let settled = false;
            const finish = (err: Error | null, value?: unknown) => {
                if (settled) return;
                settled = true;
                clearTimeout(timer);
                conn.destroy();
                if (err) reject(err);
                else resolve(value);
            };
            const timer = setTimeout(() => finish(new HerdrRpcError('timeout', `${method} timed out`)), timeoutMs);
            conn.setEncoding('utf8');
            conn.on('connect', () => conn.write(JSON.stringify({ jsonrpc: '2.0', id: ++this.seq, method, params: params ?? {} }) + '\n'));
            conn.on('data', chunk => {
                buf += chunk;
                if (buf.length > MAX_LINE) return finish(new HerdrRpcError('too_large', 'herdr-core answer too large'));
                const nl = buf.indexOf('\n');
                if (nl < 0) return;
                try {
                    const resp = JSON.parse(buf.slice(0, nl));
                    if (resp.error) finish(rpcError(resp.error));
                    else finish(null, resp.result);
                } catch (e) {
                    finish(e as Error);
                }
            });
            conn.on('error', err => finish(new HerdrRpcError('herdr_unavailable', err.message)));
            conn.on('close', () => finish(new HerdrRpcError('herdr_unavailable', 'herdr-core closed the connection')));
        });
    }

    /**
     * Calls `onEvent` for every fact change (a terminal created, its status,
     * title or labels, a doc written) until the returned function is called
     * or the connection drops (`onClose`). The snapshot that opens the
     * stream and the heartbeats are not events.
     */
    subscribe(onEvent: (event: string) => void, onClose: (err: Error) => void): () => void {
        const conn = net.createConnection(ipcPath(this.socket));
        let buf = '';
        let first = true;
        let closed = false;
        const close = (err: Error) => {
            if (closed) return;
            closed = true;
            conn.destroy();
            onClose(err);
        };
        conn.setEncoding('utf8');
        conn.on('connect', () => conn.write(JSON.stringify({ jsonrpc: '2.0', id: ++this.seq, method: 'events.subscribe', params: {} }) + '\n'));
        conn.on('data', chunk => {
            buf += chunk;
            let nl: number;
            while ((nl = buf.indexOf('\n')) >= 0) {
                const line = buf.slice(0, nl);
                buf = buf.slice(nl + 1);
                try {
                    const msg = JSON.parse(line);
                    if (first) {
                        first = false;
                        if (msg.error) return close(rpcError(msg.error));
                        continue;
                    }
                    const kind = typeof msg.params?.type === 'string' ? msg.params.type : typeof msg.method === 'string' ? msg.method : '';
                    if (kind && kind !== 'heartbeat') onEvent(kind);
                } catch {
                    /* a malformed line is skipped */
                }
            }
            if (buf.length > MAX_LINE) close(new Error('event line too large'));
        });
        conn.on('error', err => close(err));
        conn.on('close', () => close(new Error('herdr-core closed the event stream')));
        return () => {
            closed = true;
            conn.destroy();
        };
    }

    /**
     * The terminal's screen as it is drawn, colors and all: what a watch-only
     * attach sends first (the screen redrawn, with `history` lines of
     * scrollback above it), and the terminal's size. `terminal.read` gives
     * the text alone.
     */
    observe(terminal: string, history = 0, timeoutMs = 3_000): Promise<{ data: string; cols: number; rows: number }> {
        return new Promise((resolve, reject) => {
            const conn = net.createConnection(ipcPath(this.socket));
            let stage: 'hello' | 'attach' | 'screen' = 'hello';
            let lines = '';
            let frames: Buffer = Buffer.alloc(0);
            let channel = 0;
            let size = { cols: 80, rows: 24 };
            const screen: Buffer[] = [];
            let quiet: ReturnType<typeof setTimeout> | null = null;
            let cap: ReturnType<typeof setTimeout> | null = null;
            let seen = 0;
            let settled = false;
            const finish = (err: Error | null) => {
                if (settled) return;
                settled = true;
                clearTimeout(timer);
                if (quiet) clearTimeout(quiet);
                if (cap) clearTimeout(cap);
                if (channel) conn.write(encodeFrame(channel, FRAME_CLOSE, Buffer.alloc(0)));
                conn.destroy();
                if (err) reject(err);
                else resolve({ data: Buffer.concat(screen).toString('utf8'), ...size });
            };
            const timer = setTimeout(() => (screen.length ? finish(null) : finish(new HerdrRpcError('timeout', 'reading the screen timed out'))), timeoutMs);
            conn.on('connect', () => conn.write(JSON.stringify({ jsonrpc: '2.0', id: 0, method: 'hello', params: { framed: true, generation: 1 } }) + '\n'));
            conn.on('data', (chunk: Buffer) => {
                if (stage === 'hello') {
                    lines += chunk.toString('latin1');
                    const nl = lines.indexOf('\n');
                    if (nl < 0) return;
                    const reply = JSON.parse(Buffer.from(lines.slice(0, nl), 'latin1').toString('utf8'));
                    if (reply.error || !reply.result?.framed) return finish(rpcError(reply.error ?? { message: 'herdr-core would not frame' }));
                    frames = Buffer.from(lines.slice(nl + 1), 'latin1');
                    stage = 'attach';
                    // Watch only: never types or resizes, so the size asked for doesn't matter.
                    const attach = { jsonrpc: '2.0', id: 1, method: 'terminal.attach', params: { terminal, cols: 80, rows: 24, history, observe: true } };
                    conn.write(encodeFrame(0, FRAME_DATA, Buffer.from(JSON.stringify(attach))));
                } else {
                    frames = Buffer.concat([frames, chunk]);
                }
                const { frames: got, rest } = decodeFrames(frames);
                frames = rest;
                for (const f of got) {
                    if (stage === 'attach' && f.channel === 0 && f.type === FRAME_DATA) {
                        const reply = JSON.parse(f.payload.toString('utf8'));
                        if (reply.id !== 1) continue;
                        if (reply.error) return finish(rpcError(reply.error));
                        channel = Number(reply.result?.channel);
                        if (!channel) return finish(new HerdrRpcError('error', 'herdr-core gave no channel'));
                        const t = reply.result?.terminal as { cols?: number; rows?: number } | undefined;
                        size = { cols: t?.cols || 80, rows: t?.rows || 24 };
                        stage = 'screen';
                    } else if (stage === 'screen' && f.channel === channel) {
                        if (f.type === FRAME_CLOSE) return finish(null);
                        if (f.type !== FRAME_DATA) continue;
                        const before = seen;
                        screen.push(f.payload);
                        seen += f.payload.length;
                        // herdr-core ends the redraw with a ?9001 mode report;
                        // what comes after it is the program drawing on, so
                        // stop there rather than wait for it to go quiet (a
                        // TUI that never does would hold the read to the
                        // timeout and cut it mid-frame).
                        const all = Buffer.concat(screen);
                        const end = all.indexOf(PAINT_END, Math.max(0, before - PAINT_END.length));
                        if (end >= 0 && all.length > end + PAINT_END.length) {
                            screen.length = 0;
                            screen.push(all.subarray(0, end + PAINT_END.length + 1));
                            return finish(null);
                        }
                        // Cores without the marker: the redraw is one write;
                        // whatever follows closely is the program drawing on.
                        if (quiet) clearTimeout(quiet);
                        quiet = setTimeout(() => finish(null), 15);
                        if (!cap) cap = setTimeout(() => finish(null), PAINT_CAP_MS);
                    }
                }
            });
            conn.on('error', err => finish(new HerdrRpcError('herdr_unavailable', err.message)));
            conn.on('close', () => finish(screen.length ? null : new HerdrRpcError('herdr_unavailable', 'herdr-core closed the connection')));
        });
    }

    /**
     * Types `data` into a terminal as a person at a keyboard would: raw
     * bytes, no Enter added, any script. hc's own `terminal.send` always
     * presses Enter and `terminal.keys` takes key names only, so this
     * attaches for a moment at the terminal's own size (so nothing resizes)
     * and writes on the stream.
     */
    type(terminal: string, data: string, size: { cols: number; rows: number }, timeoutMs = 5_000): Promise<void> {
        return new Promise((resolve, reject) => {
            const conn = net.createConnection(ipcPath(this.socket));
            let stage: 'hello' | 'attach' | 'closing' = 'hello';
            let lines = '';
            let frames: Buffer = Buffer.alloc(0);
            let channel = 0;
            let settled = false;
            const finish = (err: Error | null) => {
                if (settled) return;
                settled = true;
                clearTimeout(timer);
                conn.destroy();
                if (err) reject(err);
                else resolve();
            };
            const timer = setTimeout(
                () => (stage === 'closing' ? finish(null) : finish(new HerdrRpcError('timeout', 'typing into the terminal timed out'))),
                timeoutMs
            );
            conn.on('connect', () => conn.write(JSON.stringify({ jsonrpc: '2.0', id: 0, method: 'hello', params: { framed: true, generation: 1 } }) + '\n'));
            conn.on('data', (chunk: Buffer) => {
                if (stage === 'hello') {
                    lines += chunk.toString('latin1');
                    const nl = lines.indexOf('\n');
                    if (nl < 0) return;
                    const reply = JSON.parse(Buffer.from(lines.slice(0, nl), 'latin1').toString('utf8'));
                    if (reply.error || !reply.result?.framed) return finish(rpcError(reply.error ?? { message: 'herdr-core would not frame' }));
                    frames = Buffer.from(lines.slice(nl + 1), 'latin1');
                    stage = 'attach';
                    const attach = {
                        jsonrpc: '2.0',
                        id: 1,
                        method: 'terminal.attach',
                        params: { terminal, cols: size.cols, rows: size.rows, history: 0, observe: false },
                    };
                    conn.write(encodeFrame(0, FRAME_DATA, Buffer.from(JSON.stringify(attach))));
                } else {
                    frames = Buffer.concat([frames, chunk]);
                }
                const { frames: got, rest } = decodeFrames(frames);
                frames = rest;
                for (const f of got) {
                    if (stage === 'attach' && f.channel === 0 && f.type === FRAME_DATA) {
                        const reply = JSON.parse(f.payload.toString('utf8'));
                        if (reply.id !== 1) continue;
                        if (reply.error) return finish(rpcError(reply.error));
                        channel = Number(reply.result?.channel);
                        if (!channel) return finish(new HerdrRpcError('error', 'herdr-core gave no channel'));
                        stage = 'closing';
                        conn.write(encodeFrame(channel, FRAME_DATA, Buffer.from(data, 'utf8')));
                        conn.write(encodeFrame(channel, FRAME_CLOSE, Buffer.alloc(0)));
                    } else if (stage === 'closing' && f.channel === channel && f.type === FRAME_CLOSE) {
                        return finish(null);
                    }
                }
            });
            conn.on('error', err => finish(new HerdrRpcError('herdr_unavailable', err.message)));
            conn.on('close', () => finish(stage === 'closing' ? null : new HerdrRpcError('herdr_unavailable', 'herdr-core closed the connection')));
        });
    }
}
