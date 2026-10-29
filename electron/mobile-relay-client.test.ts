// A desktop that the relay replaced (close 4000) must not dial back in on its
// own: two desktops sharing one pairing would otherwise replace each other
// every second and the phone would land on a different database each time.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

const { sockets, FakeSocket } = await vi.hoisted(async () => {
    const { EventEmitter } = await import('node:events');
    const sockets: FakeSocket[] = [];
    class FakeSocket extends EventEmitter {
        static OPEN = 1;
        readyState = 1;
        bufferedAmount = 0;
        sent: string[] = [];
        closed: Array<[number | undefined, string | undefined]> = [];
        pings = 0;
        terminated = false;
        constructor(public url: string) {
            super();
            sockets.push(this);
        }
        send(data: string) {
            this.sent.push(data);
        }
        close(code?: number, reason?: string) {
            this.closed.push([code, reason]);
        }
        ping() {
            this.pings++;
        }
        terminate() {
            this.terminated = true;
            this.readyState = 3;
            this.emit('close', 1006, Buffer.from(''));
        }
    }
    return { sockets, FakeSocket };
});
type FakeSocket = InstanceType<typeof FakeSocket>;

vi.mock('ws', () => ({ default: FakeSocket }));
vi.mock('./network', () => ({ getProxyNodeAgent: () => undefined }));

import { MobileRelayClient, REGISTER_TIMEOUT_MESSAGE, RELAY_CLOSE_REPLACED, REPLACED_MESSAGE } from './mobile-relay-client';

const flush = async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
};

async function connectedClient(onStateChange?: (s: { state: string }) => void) {
    const client = new MobileRelayClient({ serverUrl: 'https://relay.test', connectCode: 'code', localPort: 1, e2eEncryption: false, onStateChange });
    client.start();
    await flush();
    const ws = sockets[sockets.length - 1];
    ws.emit('open');
    ws.emit('message', JSON.stringify({ t: 'registered' }));
    expect(client.getStatus().state).toBe('connected');
    return { client, ws };
}

describe('MobileRelayClient replaced by another desktop', () => {
    beforeEach(() => {
        sockets.length = 0;
        vi.useFakeTimers();
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        vi.spyOn(console, 'log').mockImplementation(() => {});
    });
    afterEach(() => {
        vi.useRealTimers();
        vi.restoreAllMocks();
    });

    it('stands down on close 4000 instead of reconnecting', async () => {
        const states: string[] = [];
        const { client, ws } = await connectedClient(s => states.push(s.state));
        ws.emit('close', RELAY_CLOSE_REPLACED, Buffer.from('Replaced by a newer connection'));
        expect(client.getStatus()).toMatchObject({ state: 'replaced', lastError: REPLACED_MESSAGE, connectedAt: null });
        expect(states).toEqual(['connecting', 'connected', 'replaced']);

        // No backoff timer ever fires a new dial.
        await vi.advanceTimersByTimeAsync(10 * 60_000);
        await flush();
        expect(sockets).toHaveLength(1);
        expect(client.getStatus().state).toBe('replaced');
    });

    it('reconnect() takes the pairing back deliberately', async () => {
        const { client, ws } = await connectedClient();
        ws.emit('close', RELAY_CLOSE_REPLACED, Buffer.from('Replaced by a newer connection'));
        client.reconnect();
        await flush();
        expect(sockets).toHaveLength(2);
        expect(client.getStatus().state).toBe('connecting');
        const next = sockets[1];
        next.emit('open');
        expect(JSON.parse(next.sent[0]).t).toBe('register');
        next.emit('message', JSON.stringify({ t: 'registered' }));
        expect(client.getStatus().state).toBe('connected');
        expect(client.getStatus().lastError).toBeNull();
    });

    it('still auto-reconnects after an ordinary drop', async () => {
        const { client, ws } = await connectedClient();
        ws.emit('close', 1006, Buffer.from(''));
        expect(client.getStatus().state).toBe('error');
        await vi.advanceTimersByTimeAsync(1_000);
        await flush();
        expect(sockets).toHaveLength(2);
    });

    it('a replaced client that is then stopped reports stopped', async () => {
        const { client, ws } = await connectedClient();
        ws.emit('close', RELAY_CLOSE_REPLACED, Buffer.from(''));
        client.stop();
        expect(client.getStatus().state).toBe('stopped');
        await vi.advanceTimersByTimeAsync(60_000);
        expect(sockets).toHaveLength(1);
    });

    it('push() sends the frame only while registered and routes the answer to onPushResult', async () => {
        const results: unknown[] = [];
        const client = new MobileRelayClient({
            serverUrl: 'https://relay.test',
            connectCode: 'code',
            localPort: 1,
            e2eEncryption: false,
            onPushResult: frame => results.push(frame),
        });
        const frame = { t: 'push' as const, id: 'p1', notifications: [] };
        expect(client.push(frame)).toBe(false);
        client.start();
        await flush();
        const ws = sockets[sockets.length - 1];
        ws.emit('open');
        expect(client.push(frame)).toBe(false);
        ws.emit('message', JSON.stringify({ t: 'registered' }));
        expect(client.push(frame)).toBe(true);
        expect(JSON.parse(ws.sent[ws.sent.length - 1])).toEqual(frame);
        ws.emit('message', JSON.stringify({ t: 'pushed', id: 'p1', results: [{ token: 'a'.repeat(64), status: 200 }] }));
        expect(results).toEqual([{ t: 'pushed', id: 'p1', results: [{ token: 'a'.repeat(64), status: 200 }] }]);
        client.stop();
    });

    it('keeps a live connection while the relay answers pings', async () => {
        const { client, ws } = await connectedClient();
        for (let i = 0; i < 4; i++) {
            await vi.advanceTimersByTimeAsync(15_000);
            ws.emit('pong');
        }
        expect(ws.pings).toBe(4);
        expect(ws.terminated).toBe(false);
        expect(client.getStatus().state).toBe('connected');
        client.stop();
    });

    it('drops and redials a connection that stopped answering pings', async () => {
        const { client, ws } = await connectedClient();
        await vi.advanceTimersByTimeAsync(15_000);
        expect(ws.pings).toBe(1);
        // No pong: the next beat gives up on the socket.
        await vi.advanceTimersByTimeAsync(15_000);
        expect(ws.terminated).toBe(true);
        expect(client.getStatus().state).toBe('error');
        await vi.advanceTimersByTimeAsync(1_000);
        await flush();
        expect(sockets).toHaveLength(2);
        // The dead socket's timer is gone; only the new one pings.
        const next = sockets[1];
        next.emit('open');
        next.emit('message', JSON.stringify({ t: 'registered' }));
        await vi.advanceTimersByTimeAsync(15_000);
        expect(ws.pings).toBe(1);
        expect(next.pings).toBe(1);
        client.stop();
    });

    it('drops a socket the relay never registers, says why, and keeps saying it while redialing', async () => {
        const client = new MobileRelayClient({ serverUrl: 'https://relay.test', connectCode: 'code', localPort: 1, e2eEncryption: false });
        client.start();
        await flush();
        const ws = sockets[0];
        expect(client.getStatus().state).toBe('connecting');
        // Neither 'open' nor 'error' ever comes: a proxy that swallows the connection.
        await vi.advanceTimersByTimeAsync(20_000);
        expect(ws.terminated).toBe(true);
        expect(client.getStatus()).toMatchObject({ state: 'error', lastError: REGISTER_TIMEOUT_MESSAGE });
        await vi.advanceTimersByTimeAsync(1_000);
        await flush();
        expect(sockets).toHaveLength(2);
        expect(client.getStatus()).toMatchObject({ state: 'error', lastError: REGISTER_TIMEOUT_MESSAGE });
        sockets[1].emit('open');
        sockets[1].emit('message', JSON.stringify({ t: 'registered' }));
        expect(client.getStatus()).toMatchObject({ state: 'connected', lastError: null });
        // A registered socket is not timed out later.
        await vi.advanceTimersByTimeAsync(20_000);
        expect(sockets[1].terminated).toBe(false);
        client.stop();
    });

    it("keeps the relay's own rejection instead of the timeout's guess", async () => {
        const client = new MobileRelayClient({ serverUrl: 'https://relay.test', connectCode: 'code', localPort: 1, e2eEncryption: false });
        vi.spyOn(console, 'error').mockImplementation(() => {});
        client.start();
        await flush();
        sockets[0].emit('open');
        sockets[0].emit('message', JSON.stringify({ t: 'error', message: 'Invalid relay token' }));
        await vi.advanceTimersByTimeAsync(20_000);
        expect(sockets[0].terminated).toBe(false);
        expect(client.getStatus()).toMatchObject({ state: 'error', lastError: 'Invalid relay token' });
        client.stop();
    });

    it('a dial that never settles is thrown away and redialed by the watchdog', async () => {
        const client = new MobileRelayClient({ serverUrl: 'https://relay.test', connectCode: 'code', localPort: 1, e2eEncryption: false });
        client.start();
        await flush();
        // Lose the register timer: neither 'open', 'error' nor the timeout ever fires.
        (client as unknown as { clearRegisterTimer(): void }).clearRegisterTimer();
        await vi.advanceTimersByTimeAsync(60_000);
        expect(sockets).toHaveLength(1);
        expect(client.getStatus().state).toBe('connecting');
        await vi.advanceTimersByTimeAsync(15_000);
        await flush();
        expect(sockets).toHaveLength(2);
        sockets[1].ping = () => sockets[1].emit('pong');
        sockets[1].emit('open');
        sockets[1].emit('message', JSON.stringify({ t: 'registered' }));
        expect(client.getStatus().state).toBe('connected');
        // A registered connection is left alone.
        await vi.advanceTimersByTimeAsync(120_000);
        expect(sockets).toHaveLength(2);
        client.stop();
    });

    it('the watchdog never cuts into ordinary backoff', async () => {
        const client = new MobileRelayClient({ serverUrl: 'https://relay.test', connectCode: 'code', localPort: 1, e2eEncryption: false });
        client.start();
        await flush();
        // Each dial times out after 20 s; backoff grows to 30 s. Every redial comes from the backoff, never a reconnect().
        const reconnect = vi.spyOn(client, 'reconnect');
        await vi.advanceTimersByTimeAsync(10 * 60_000);
        expect(reconnect).not.toHaveBeenCalled();
        expect(sockets.length).toBeGreaterThan(5);
        client.stop();
    });
});
