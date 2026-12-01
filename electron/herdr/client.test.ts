import fs from 'fs';
import net from 'net';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import http from 'http';
import { HerdrCoreClient } from './core-client';
import { HerdrClient, HerdrRpcError, herdrSocketCandidates, herdrSocketPath, ipcPath, setHerdrCallRelay, socketPresent } from './client';

const home = os.homedir();

describe('herdr sockets', () => {
    it('defaults to ~/.config/herdr', () => {
        expect(herdrSocketPath(undefined, {})).toBe(path.join(home, '.config', 'herdr', 'herdr.sock'));
        expect(herdrSocketPath('work', {})).toBe(path.join(home, '.config', 'herdr', 'sessions', 'work', 'herdr.sock'));
    });

    it('follows XDG_CONFIG_HOME and the socket overrides, as herdr does', () => {
        expect(herdrSocketPath(undefined, { XDG_CONFIG_HOME: '/x' })).toBe(path.join('/x', 'herdr', 'herdr.sock'));
        expect(herdrSocketPath(undefined, { HERDR_SOCKET_PATH: '/s.sock' })).toBe('/s.sock');
        expect(herdrSocketPath(undefined, { HERDR_SOCKET: '/old.sock' })).toBe('/old.sock');
        // A named session ignores the override for the default one.
        expect(herdrSocketPath('work', { HERDR_SOCKET_PATH: '/s.sock', XDG_CONFIG_HOME: '/x' })).toBe(
            path.join('/x', 'herdr', 'sessions', 'work', 'herdr.sock')
        );
    });

    it("tries Alma's environment, then the login shell's, then the plain default", () => {
        const candidates = herdrSocketCandidates([{}, { XDG_CONFIG_HOME: '/x', HERDR_SESSION: 'work' }]);
        expect(candidates).toEqual([
            path.join(home, '.config', 'herdr', 'herdr.sock'),
            path.join('/x', 'herdr', 'sessions', 'work', 'herdr.sock'),
            path.join('/x', 'herdr', 'herdr.sock'),
        ]);
    });
});

describe('ipcPath', () => {
    it('names the pipe herdr listens on in Windows, and leaves other paths alone', () => {
        const sock = 'C:\\Users\\v\\AppData\\Roaming\\herdr\\herdr.sock';
        expect(ipcPath(sock, 'win32')).toBe(`\\\\.\\pipe\\${sock}`);
        expect(ipcPath(`\\\\.\\pipe\\${sock}`, 'win32')).toBe(`\\\\.\\pipe\\${sock}`);
        expect(ipcPath('/home/u/.config/herdr/herdr.sock', 'linux')).toBe('/home/u/.config/herdr/herdr.sock');
    });

    it('counts a Windows pipe path as a socket to try, though it is no file (Discord: Laute)', () => {
        expect(socketPresent('//./pipe/herdr-core', 'win32')).toBe(true);
        expect(socketPresent('\\\\.\\pipe\\herdr-core', 'win32')).toBe(true);
        expect(socketPresent('//./pipe/herdr-core', 'linux')).toBe(false);
        expect(socketPresent(path.join(os.tmpdir(), 'no-such-herdr.sock'))).toBe(false);
    });

    it('reaches a herdr listening at the socket path on this platform', async () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-ipc-'));
        const sock = path.join(dir, 'herdr.sock');
        const server = net.createServer(conn =>
            conn.on('data', d => conn.write(JSON.stringify({ id: JSON.parse(String(d)).id, result: { ok: true } }) + '\n'))
        );
        await new Promise<void>(resolve => server.listen(ipcPath(sock), resolve));
        // herdr on Windows leaves a plain file with its pid at the path.
        if (process.platform === 'win32') fs.writeFileSync(sock, '1:1');
        try {
            expect(await new HerdrClient(() => [sock]).call('ping', {}, 5_000)).toEqual({ ok: true });
        } finally {
            server.close();
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});

describe('call deadline', () => {
    // alma-releases#794: Node busy past a read's deadline took the answer
    // waiting in the socket for a timeout, and the hub said herdr stopped.
    it('takes an answer that arrived while Node was busy past the deadline', async () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-late-'));
        const sock = path.join(dir, 'core.sock');
        const server = net.createServer(conn =>
            conn.on('data', d => {
                const id = JSON.parse(String(d)).id;
                conn.write(JSON.stringify({ jsonrpc: '2.0', id, result: { ok: true } }) + '\n');
                // The answer is in the socket; the loop stays busy past the deadline.
                const until = Date.now() + 150;
                while (Date.now() < until) {
                    /* busy */
                }
            })
        );
        await new Promise<void>(resolve => server.listen(ipcPath(sock), resolve));
        try {
            expect(await new HerdrCoreClient(() => [sock]).call('terminal.list', {}, 50)).toEqual({ ok: true });
        } finally {
            server.close();
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});

// herdr sleeps 100ms when a new connection's first read finds nothing, and
// Node's write comes a loop turn after connecting: the one-shot calls go
// through the Go server, which writes first (server-go/internal/herdrsock).
describe('HerdrClient through the Go relay', () => {
    const relayAt = async (handler: http.RequestListener) => {
        const server = http.createServer(handler);
        await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
        const { port } = server.address() as net.AddressInfo;
        return { url: `http://127.0.0.1:${port}/__alma_go/herdr-socket-call`, close: () => new Promise(r => server.close(r)) };
    };
    const body = (req: http.IncomingMessage) =>
        new Promise<Record<string, unknown>>(resolve => {
            let b = '';
            req.on('data', c => (b += c));
            req.on('end', () => resolve(JSON.parse(b)));
        });

    it('hands the request line to Go and reads the answer it got back', async () => {
        const seen: Array<{ secret: unknown; body: Record<string, unknown> }> = [];
        const relay = await relayAt(async (req, res) => {
            const b = await body(req);
            seen.push({ secret: req.headers['x-alma-go-secret'], body: b });
            const id = JSON.parse(String(b.line)).id;
            res.end(JSON.stringify({ id, result: { pong: true } }));
        });
        setHerdrCallRelay({ url: relay.url, secret: 's3' });
        try {
            const client = new HerdrClient(() => ['/tmp/never-dialed.sock']);
            await expect(client.call('ping', {}, 1_000)).resolves.toEqual({ pong: true });
            expect(seen).toHaveLength(1);
            expect(seen[0].secret).toBe('s3');
            expect(seen[0].body.socket).toBe('/tmp/never-dialed.sock');
            expect(seen[0].body.timeoutMs).toBe(1_000);
            expect(JSON.parse(String(seen[0].body.line))).toMatchObject({ method: 'ping', params: {} });
        } finally {
            setHerdrCallRelay(null);
            await relay.close();
        }
    });

    it("keeps herdr's errors and Go's failures as HerdrRpcErrors", async () => {
        let answer: [number, string] = [200, JSON.stringify({ id: 'x', error: { code: 'pane_not_found', message: 'no pane' } })];
        const relay = await relayAt((_req, res) => {
            res.statusCode = answer[0];
            res.end(answer[1]);
        });
        setHerdrCallRelay({ url: relay.url, secret: 's' });
        try {
            const client = new HerdrClient(() => ['/tmp/x.sock']);
            await expect(client.call('pane.read')).rejects.toMatchObject({ code: 'pane_not_found' });
            answer = [502, JSON.stringify({ code: 'herdr_unavailable', message: 'dial unix: no such file' })];
            const err = (await client.call('ping').catch((e: unknown) => e)) as HerdrRpcError;
            expect(err).toBeInstanceOf(HerdrRpcError);
            expect(err.code).toBe('herdr_unavailable');
        } finally {
            setHerdrCallRelay(null);
            await relay.close();
        }
    });

    it('dials herdr itself when the relay is gone', async () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-relay-'));
        const sock = path.join(dir, 'herdr.sock');
        const server = net.createServer(conn =>
            conn.on('data', d => conn.write(JSON.stringify({ id: JSON.parse(String(d)).id, result: { direct: true } }) + '\n'))
        );
        await new Promise<void>(resolve => server.listen(sock, resolve));
        const relay = await relayAt(() => {});
        await relay.close();
        setHerdrCallRelay({ url: relay.url, secret: 's' });
        try {
            await expect(new HerdrClient(() => [sock]).call('ping', {}, 2_000)).resolves.toEqual({ direct: true });
        } finally {
            setHerdrCallRelay(null);
            await new Promise(r => server.close(r));
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});
