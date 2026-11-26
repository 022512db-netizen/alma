/**
 * The main process shares ONE connection with the computer-use daemon, which
 * answers it strictly one request at a time. A request that times out — most
 * often only because it was queued behind a slow capture — must be cancelled
 * alone: the shared connection stays up and later screenshots succeed. It used
 * to destroy the socket, failing every other in-flight request with
 * "computer-use daemon disconnected" (the phone's "No picture yet").
 */

import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { createConnection, createServer, type Server, type Socket } from 'node:net';
import { mkdtempSync, rmSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { ComputerUseError, DaemonConnection } from './computerUseConnection';

const sleep = (ms: number) => new Promise(r => setTimeout(r, ms));

type Behaviour = (args: Record<string, unknown>) => { delay: number; data?: unknown } | 'hang';

/** A stand-in daemon: serial per connection, like Daemon.swift `serve()`. */
async function fakeDaemon(dir: string, behaviours: Record<string, Behaviour>) {
    const socketPath = path.join(dir, `d${Math.random().toString(36).slice(2, 8)}.sock`);
    const sockets: Socket[] = [];
    const served: string[] = [];
    const server: Server = createServer(sock => {
        sockets.push(sock);
        sock.on('error', () => undefined);
        let buf = '';
        let chain: Promise<void> = Promise.resolve();
        sock.on('data', d => {
            buf += d.toString();
            let nl = buf.indexOf('\n');
            while (nl !== -1) {
                const req = JSON.parse(buf.slice(0, nl)) as { id: string; cmd: string; args: Record<string, unknown> };
                buf = buf.slice(nl + 1);
                chain = chain.then(async () => {
                    const b = behaviours[req.cmd]?.(req.args) ?? { delay: 0, data: {} };
                    if (b === 'hang') return new Promise<void>(() => undefined);
                    await sleep(b.delay);
                    served.push(req.cmd);
                    if (!sock.destroyed) sock.write(JSON.stringify({ id: req.id, ok: true, data: b.data ?? {} }) + '\n');
                });
                nl = buf.indexOf('\n');
            }
        });
    });
    await new Promise<void>(r => server.listen(socketPath, r));
    return {
        socketPath,
        sockets,
        served,
        close: () => {
            for (const s of sockets) s.destroy();
            return new Promise<void>(r => server.close(() => r()));
        },
    };
}

function connect(socketPath: string, handlers: ConstructorParameters<typeof DaemonConnection>[1] = {}): Promise<DaemonConnection> {
    return new Promise((resolve, reject) => {
        const s = createConnection({ path: socketPath });
        s.once('error', reject);
        s.once('connect', () => resolve(new DaemonConnection(s, handlers)));
    });
}

const SHOT = { delay: 150, data: { path: '/tmp/s.jpg', width: 1280, height: 800 } };

let dir: string;
beforeAll(() => {
    dir = mkdtempSync(path.join(os.tmpdir(), 'cu-'));
});
afterAll(() => rmSync(dir, { recursive: true, force: true }));

describe('DaemonConnection', () => {
    let daemon: Awaited<ReturnType<typeof fakeDaemon>> | null = null;
    afterEach(async () => {
        await daemon?.close();
        daemon = null;
    });

    it('a timed-out request is cancelled alone: the shared connection keeps serving screenshots', async () => {
        daemon = await fakeDaemon(dir, { shot_display: () => SHOT, session_state: () => ({ delay: 0, data: { locked: false } }) });
        const conn = await connect(daemon.socketPath);

        // The lock poll queues behind a slow capture and runs out of time.
        const shot = conn.request('shot_display', {}, { timeoutMs: 2_000 });
        const poll = conn.request('session_state', {}, { timeoutMs: 50 });

        const pollErr = (await poll.catch(e => e)) as ComputerUseError;
        expect(pollErr).toBeInstanceOf(ComputerUseError);
        expect(pollErr.code).toBe('timeout');
        expect(pollErr.retryable).toBe(true);
        expect(conn.usable).toBe(true);
        expect(conn.socket.destroyed).toBe(false);

        // The capture in flight is untouched by its neighbour's timeout.
        await expect(shot).resolves.toMatchObject({ width: 1280, height: 800 });
        // And the next capture goes out on the very same connection.
        await expect(conn.request('shot_display', {}, { timeoutMs: 2_000 })).resolves.toMatchObject({ width: 1280 });
        expect(daemon.sockets).toHaveLength(1);
        // The timed-out poll's late answer arrived and was dropped quietly.
        expect(daemon.served).toEqual(['shot_display', 'session_state', 'shot_display']);
        expect(conn.queued).toBe(0);
        conn.close();
    });

    it('a request cancelled by its caller leaves the connection up', async () => {
        daemon = await fakeDaemon(dir, { shot_display: () => SHOT });
        const conn = await connect(daemon.socketPath);
        const ac = new AbortController();
        const first = conn.request('shot_display', {}, { timeoutMs: 2_000, signal: ac.signal });
        ac.abort();
        await expect(first).rejects.toMatchObject({ code: 'aborted' });
        await expect(conn.request('shot_display', {}, { timeoutMs: 2_000 })).resolves.toMatchObject({ width: 1280 });
        expect(conn.usable).toBe(true);
        conn.close();
    });

    it('a daemon wedged on one request is reset; requests behind it get a retryable connection_reset', async () => {
        daemon = await fakeDaemon(dir, { stuck_capture: () => 'hang', shot_display: () => SHOT });
        const onClose = vi.fn();
        const conn = await connect(daemon.socketPath, { onClose });

        const stuck = conn.request('stuck_capture', {}, { timeoutMs: 80 });
        const queued = conn.request('shot_display', {}, { timeoutMs: 5_000 });

        await expect(stuck).rejects.toMatchObject({ code: 'timeout' });
        const queuedErr = (await queued.catch(e => e)) as ComputerUseError;
        expect(queuedErr).toBeInstanceOf(ComputerUseError);
        expect(queuedErr.code).toBe('connection_reset');
        expect(queuedErr.retryable).toBe(true);
        expect(queuedErr.message).not.toMatch(/daemon disconnected/);
        expect(conn.usable).toBe(false);
        await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));

        // Rebuilt: a fresh connection to the same (still running) daemon.
        // Its serve loop for the old connection is still stuck, but a new
        // connection is served on its own (Daemon.swift's concurrent queue).
        const fresh = await connect(daemon.socketPath);
        await expect(fresh.request('shot_display', {}, { timeoutMs: 2_000 })).resolves.toMatchObject({ width: 1280 });
        fresh.close();
    });

    it('a request that only waited behind a slow head does not reset the connection', async () => {
        daemon = await fakeDaemon(dir, { slow: () => ({ delay: 200 }), shot_display: () => SHOT });
        const conn = await connect(daemon.socketPath);
        const slow = conn.request('slow', {}, { timeoutMs: 1_000 });
        const waiting = conn.request('shot_display', {}, { timeoutMs: 60 });
        await expect(waiting).rejects.toMatchObject({ code: 'timeout' });
        await expect(slow).resolves.toEqual({});
        expect(conn.usable).toBe(true);
        conn.close();
    });

    it('the daemon going away is reported as helper_disconnected', async () => {
        daemon = await fakeDaemon(dir, { stuck_capture: () => 'hang' });
        const conn = await connect(daemon.socketPath);
        const p = conn.request('stuck_capture', {}, { timeoutMs: 5_000 });
        await vi.waitFor(() => expect(daemon!.sockets).toHaveLength(1));
        daemon.sockets[0].destroy();
        await expect(p).rejects.toMatchObject({ code: 'helper_disconnected', retryable: true });
        expect(conn.usable).toBe(false);
    });
});

describe('computerUseManager over the shared connection', () => {
    const realPlatform = process.platform;
    afterAll(() => Object.defineProperty(process, 'platform', { value: realPlatform }));

    it('after one request times out, the next screenshot succeeds on the same connection', async () => {
        const userData = mkdtempSync(path.join(dir, 'ud-'));
        vi.doMock('../headless/electron-shim', () => ({
            app: { isReady: () => true, getPath: () => userData, getAppPath: () => userData, on: () => undefined },
            systemPreferences: { getMediaAccessStatus: () => 'not-determined', isTrustedAccessibilityClient: () => false },
        }));
        Object.defineProperty(process, 'platform', { value: 'darwin' });
        vi.resetModules();
        const { computerUseManager } = await import('./computerUseManager');
        const daemon = await fakeDaemon(dir, { shot_display: () => SHOT, session_state: () => ({ delay: 0, data: { locked: false } }) });
        const m = computerUseManager as unknown as {
            socketPath: string;
            connectOnce(): Promise<void>;
            call(cmd: string, args: object, timeoutMs: number): Promise<unknown>;
            conn: DaemonConnection | null;
        };
        m.socketPath = daemon.socketPath;
        try {
            // Attach to the stand-in daemon the way ensureConnected does for a
            // daemon that is already running (no helper binary is spawned:
            // later calls find the connection usable and go straight out).
            await m.connectOnce();
            const conn = m.conn;
            expect(conn).not.toBeNull();

            const shot = computerUseManager.shotDisplay({ out: path.join(dir, 's.jpg'), max_width: 1280 });
            const poll = m.call('session_state', {}, 50);
            await expect(poll).rejects.toMatchObject({ code: 'timeout' });
            await expect(shot).resolves.toMatchObject({ width: 1280, height: 800 });
            await expect(computerUseManager.shotDisplay({ out: path.join(dir, 's.jpg'), max_width: 1280 })).resolves.toMatchObject({ width: 1280 });

            expect(m.conn).toBe(conn);
            expect(daemon.sockets).toHaveLength(1);
        } finally {
            m.conn?.close();
            await daemon.close();
            vi.doUnmock('../headless/electron-shim');
        }
    });
});
