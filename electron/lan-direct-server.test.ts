import http from 'http';
import type { AddressInfo } from 'net';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import WebSocket from 'ws';
import { E2ESession } from '../src/lib/relayE2E/session';
import { LanDirectServer, lanHosts, ufwEnabled } from './lan-direct-server';

const CODE = 'A'.repeat(43);

/** Drives the phone side (initiator) of the tunnel over a real socket. */
function connectClient(port: number, code: string) {
    const ws = new WebSocket(`ws://127.0.0.1:${port}/__alma_e2e__?v=1`);
    const frames: Record<string, unknown>[] = [];
    let readyResolve!: () => void;
    const ready = new Promise<void>(resolve => (readyResolve = resolve));
    const closed = new Promise<number>(resolve => ws.on('close', code => resolve(code)));
    const errors: string[] = [];
    const session = new E2ESession({
        role: 'initiator',
        code,
        send: data => ws.send(data, { binary: typeof data !== 'string' }),
        onReady: () => readyResolve(),
        onFrame: frame => frames.push(frame),
        onError: message => errors.push(message),
    });
    ws.on('open', () => void session.start());
    ws.on('message', (data: WebSocket.RawData, isBinary: boolean) => {
        void session.onMessage(isBinary ? new Uint8Array(data as Buffer) : data.toString());
    });
    return { ws, session, frames, ready, closed, errors };
}

async function waitFor(predicate: () => boolean, timeoutMs = 5000): Promise<void> {
    const deadline = Date.now() + timeoutMs;
    while (!predicate()) {
        if (Date.now() > deadline) throw new Error('timed out');
        await new Promise(resolve => setTimeout(resolve, 10));
    }
}

describe('LanDirectServer', () => {
    let local: http.Server;
    let server: LanDirectServer;

    beforeEach(async () => {
        local = http.createServer((_req, res) => res.end('local'));
        await new Promise<void>(resolve => local.listen(0, '127.0.0.1', resolve));
        server = new LanDirectServer({ code: CODE, localPort: (local.address() as AddressInfo).port });
        await server.start();
    });

    afterEach(() => {
        server.stop();
        local.close();
    });

    it('completes the handshake with the right code and serves the LAN candidates', async () => {
        expect(server.port).toBeGreaterThan(0);
        const client = connectClient(server.port!, CODE);
        await client.ready;
        expect(client.session.usesBinaryFrames()).toBe(true);
        await client.session.sendFrame({ t: 'hreq', id: '1', method: 'GET', path: '/__alma_lan__?x=1', headers: {} });
        await waitFor(() => client.frames.some(frame => frame.t === 'hend'));

        const res = client.frames.find(frame => frame.t === 'hres') as { status: number; headers: Record<string, string> };
        expect(res.status).toBe(200);
        expect(res.headers['content-type']).toContain('application/json');
        const body = client.frames
            .filter(frame => frame.t === 'hchunk')
            .map(frame => Buffer.from(frame.b as Uint8Array).toString())
            .join('');
        const parsed = JSON.parse(body) as { port: number; hosts: string[] };
        expect(parsed.port).toBe(server.port);
        expect(parsed.hosts[0]).toMatch(/\.local$/);
        expect(parsed.hosts).toEqual(lanHosts());

        // Other requests still reach the local API.
        await client.session.sendFrame({ t: 'hreq', id: '2', method: 'GET', path: '/api/x', headers: {} });
        await waitFor(() => client.frames.some(frame => frame.t === 'hend' && frame.id === '2'));
        const chunk = client.frames.find(frame => frame.t === 'hchunk' && frame.id === '2');
        expect(Buffer.from(chunk?.b as Uint8Array).toString()).toBe('local');
        client.ws.close();
    });

    it('never readies a session with the wrong code and closes it', async () => {
        const client = connectClient(server.port!, 'B'.repeat(43));
        let ready = false;
        void client.ready.then(() => (ready = true));
        await client.closed;
        expect(ready).toBe(false);
        expect(client.session.isReady()).toBe(false);
        expect(client.errors.join(' ')).toMatch(/authentication failed/);
    });

    it('refuses other upgrade paths and answers plain HTTP with an empty 404', async () => {
        const refused = await new Promise<string>(resolve => {
            const ws = new WebSocket(`ws://127.0.0.1:${server.port}/other`);
            ws.on('open', () => resolve('open'));
            ws.on('error', () => resolve('error'));
        });
        expect(refused).toBe('error');

        const res = await fetch(`http://127.0.0.1:${server.port}/__alma_e2e__`);
        expect(res.status).toBe(404);
        expect(await res.text()).toBe('');
    });

    it('lists only private IPv4 addresses after the .local hostname', () => {
        const hosts = lanHosts();
        expect(hosts[0]).toMatch(/^[^.]+\.local$/);
        for (const host of hosts.slice(1)) expect(host).toMatch(/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/);
    });
});

describe('ufwEnabled', () => {
    it('reads ENABLED from ufw.conf', () => {
        expect(ufwEnabled('# comment\nENABLED=yes\nLOGLEVEL=low\n')).toBe(true);
        expect(ufwEnabled('ENABLED="yes"')).toBe(true);
        expect(ufwEnabled('ENABLED=no\n')).toBe(false);
        expect(ufwEnabled('#ENABLED=yes\n')).toBe(false);
    });
});
