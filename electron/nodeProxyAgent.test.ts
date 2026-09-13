import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import * as http from 'node:http';
import * as https from 'node:https';
import * as net from 'node:net';
import { rootCertificates } from 'node:tls';
import { WebSocket, WebSocketServer } from 'ws';
import { buildProxyUrl, createProxyNodeAgent } from './nodeProxyAgent';
import type { ProxySettings } from './network';

const proxy: ProxySettings = { enabled: true, type: 'http', host: '127.0.0.1', port: 1 };
const username = 'user:@ /';
const password = 'pass:@ /';

function port(server: net.Server): number {
    const address = server.address();
    if (!address || typeof address === 'string') throw new Error('Test server has no TCP address');
    return address.port;
}

describe('standard Node proxy agents', () => {
    let directory: string;
    let origin: https.Server;
    let httpProxy: http.Server;
    let httpsProxy: https.Server;
    let socksProxy: net.Server;
    let wsOrigin: http.Server;
    let wsServer: WebSocketServer;
    let originCa: string;
    let proxyCa: string;
    const sockets = new Set<net.Socket>();
    const connectAuth: string[] = [];
    const socksAuth: Array<{ username: string; password: string }> = [];

    function track(socket: net.Socket): void {
        sockets.add(socket);
        socket.once('close', () => sockets.delete(socket));
        socket.on('error', () => socket.destroy());
    }

    beforeAll(async () => {
        directory = mkdtempSync(join(tmpdir(), 'alma-node-proxy-'));
        function certificate(name: string) {
            const key = join(directory, `${name}.key`);
            const cert = join(directory, `${name}.pem`);
            execFileSync(
                'openssl',
                [
                    'req',
                    '-x509',
                    '-newkey',
                    'rsa:2048',
                    '-keyout',
                    key,
                    '-out',
                    cert,
                    '-days',
                    '2',
                    '-nodes',
                    '-subj',
                    `/CN=alma-test-${name}`,
                    '-addext',
                    'subjectAltName=DNS:localhost,IP:127.0.0.1',
                ],
                { stdio: 'ignore' }
            );
            return { key: readFileSync(key), cert: readFileSync(cert, 'utf8') };
        }
        const originCertificate = certificate('origin');
        const proxyCertificate = certificate('proxy');
        originCa = originCertificate.cert;
        proxyCa = proxyCertificate.cert;
        origin = https.createServer(originCertificate, (_request, response) => response.end('PROXY-ROUNDTRIP-OK'));
        // Failed trust checks are expected, not uncaught server errors.
        origin.on('tlsClientError', () => {});
        function tunnel(request: http.IncomingMessage, socket: net.Socket, head: Buffer): void {
            track(socket);
            connectAuth.push(String(request.headers['proxy-authorization'] || ''));
            const address = new URL(`http://${request.url}`);
            const upstream = net.connect(Number(address.port), address.hostname);
            track(upstream);
            upstream.once('connect', () => {
                socket.write('HTTP/1.1 200 Connection Established\r\n\r\n');
                if (head.length) upstream.write(head);
                socket.pipe(upstream).pipe(socket);
            });
            socket.once('close', () => upstream.destroy());
        }
        httpProxy = http.createServer();
        httpProxy.on('connect', tunnel);
        httpsProxy = https.createServer(proxyCertificate);
        httpsProxy.on('connect', tunnel);
        httpsProxy.on('tlsClientError', () => {});
        // Real SOCKS5 negotiation, authentication and tunnel, not a mocked agent.
        socksProxy = net.createServer(socket => {
            track(socket);
            let bytes = Buffer.alloc(0);
            let phase: 'greeting' | 'auth' | 'request' = 'greeting';
            const receive = (data: Buffer) => {
                bytes = Buffer.concat([bytes, data]);
                if (phase === 'greeting') {
                    if (bytes.length < 2 || bytes.length < 2 + bytes[1]) return;
                    bytes = bytes.subarray(2 + bytes[1]);
                    socket.write(Buffer.from([5, 2]));
                    phase = 'auth';
                }
                if (phase === 'auth') {
                    if (bytes.length < 2 || bytes.length < 3 + bytes[1]) return;
                    const userLength = bytes[1];
                    const passwordLength = bytes[2 + userLength];
                    if (bytes.length < 3 + userLength + passwordLength) return;
                    socksAuth.push({
                        username: bytes.subarray(2, 2 + userLength).toString(),
                        password: bytes.subarray(3 + userLength, 3 + userLength + passwordLength).toString(),
                    });
                    bytes = bytes.subarray(3 + userLength + passwordLength);
                    socket.write(Buffer.from([1, 0]));
                    phase = 'request';
                }
                if (phase === 'request') {
                    if (bytes.length < 10) return;
                    if (bytes[0] !== 5 || bytes[1] !== 1 || bytes[3] !== 1) return socket.destroy();
                    const host = Array.from(bytes.subarray(4, 8)).join('.');
                    const upstream = net.connect(bytes.readUInt16BE(8), host);
                    track(upstream);
                    const remainder = bytes.subarray(10);
                    socket.off('data', receive);
                    upstream.once('connect', () => {
                        socket.write(Buffer.from([5, 0, 0, 1, 127, 0, 0, 1, 0, 0]));
                        if (remainder.length) upstream.write(remainder);
                        socket.pipe(upstream).pipe(socket);
                    });
                    socket.once('close', () => upstream.destroy());
                }
            };
            socket.on('data', receive);
        });
        wsOrigin = http.createServer();
        wsServer = new WebSocketServer({ server: wsOrigin });
        wsServer.on('connection', socket => socket.on('message', data => socket.send(data)));
        await Promise.all(
            [origin, httpProxy, httpsProxy, socksProxy, wsOrigin].map(server => new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve)))
        );
    });

    afterAll(async () => {
        wsServer?.clients.forEach(socket => socket.terminate());
        sockets.forEach(socket => socket.destroy());
        await Promise.all(
            [origin, httpProxy, httpsProxy, socksProxy, wsOrigin].filter(Boolean).map(server => new Promise<void>(resolve => server.close(() => resolve())))
        );
        if (directory) rmSync(directory, { recursive: true, force: true });
    });

    async function request(settings: ProxySettings, ca?: string[], requestCa?: string[]): Promise<string> {
        const agent = createProxyNodeAgent(settings, ca);
        expect(agent).toBeInstanceOf(http.Agent);
        try {
            return await new Promise<string>((resolve, reject) => {
                const req = https.get(`https://127.0.0.1:${port(origin)}/`, { agent, ...(requestCa ? { ca: requestCa } : {}) }, response => {
                    let body = '';
                    response.setEncoding('utf8');
                    response.on('data', chunk => {
                        body += chunk;
                    });
                    response.on('end', () => resolve(body));
                    response.on('error', reject);
                });
                req.setTimeout(3000, () => req.destroy(new Error('Proxy fixture timed out')));
                req.on('error', reject);
            });
        } finally {
            agent?.destroy();
        }
    }

    it('disabled/incomplete proxy does not create an agent', () => {
        expect(createProxyNodeAgent({ ...proxy, enabled: false })).toBeUndefined();
        expect(createProxyNodeAgent({ ...proxy, host: '' })).toBeUndefined();
        expect(createProxyNodeAgent({ ...proxy, port: 0 })).toBeUndefined();
    });

    it('encodes reserved credentials and brackets IPv6', () => {
        const url = new URL(buildProxyUrl({ ...proxy, host: '::1', port: 8080, username, password }));
        expect(url.hostname).toBe('[::1]');
        expect(decodeURIComponent(url.username)).toBe(username);
        expect(decodeURIComponent(url.password)).toBe(password);
    });

    it('HTTP CONNECT still rejects an untrusted origin', async () => {
        await expect(request({ ...proxy, port: port(httpProxy) })).rejects.toThrow(/self.signed/i);
    });

    it('HTTP CONNECT carries origin CA and exact Basic credentials', async () => {
        expect(await request({ ...proxy, port: port(httpProxy), username, password }, [...rootCertificates, originCa])).toBe('PROXY-ROUNDTRIP-OK');
        expect(connectAuth.at(-1)).toBe(`Basic ${Buffer.from(`${username}:${password}`).toString('base64')}`);
    });

    it('HTTPS CONNECT rejects an untrusted proxy even with a trusted origin', async () => {
        await expect(request({ ...proxy, type: 'https', port: port(httpsProxy) }, [...rootCertificates, originCa])).rejects.toThrow(/self.signed/i);
    });

    it('HTTPS CONNECT trusts both proxy and origin without disabling verification', async () => {
        expect(await request({ ...proxy, type: 'https', port: port(httpsProxy) }, [...rootCertificates, originCa, proxyCa])).toBe('PROXY-ROUNDTRIP-OK');
    });

    it('trusting only the HTTPS proxy does not bypass origin verification', async () => {
        await expect(request({ ...proxy, type: 'https', port: port(httpsProxy) }, [...rootCertificates, proxyCa])).rejects.toThrow(/self.signed/i);
    });

    it('explicit request CA overrides the agent default rather than broadening trust', async () => {
        await expect(request({ ...proxy, port: port(httpProxy) }, [...rootCertificates, originCa], [proxyCa])).rejects.toThrow(/self.signed/i);
    });

    it('SOCKS preserves origin verification and supports CA plus reserved credentials', async () => {
        const settings: ProxySettings = { ...proxy, type: 'socks5', port: port(socksProxy), username, password };
        await expect(request(settings)).rejects.toThrow(/self.signed/i);
        expect(await request(settings, [...rootCertificates, originCa])).toBe('PROXY-ROUNDTRIP-OK');
        expect(socksAuth.at(-1)).toEqual({ username, password });
    });

    it('the same standard agent supports an actual ws handshake and echo', async () => {
        const agent = createProxyNodeAgent({ ...proxy, port: port(httpProxy) });
        const socket = new WebSocket(`ws://127.0.0.1:${port(wsOrigin)}/`, { agent });
        try {
            const echoed = await new Promise<string>((resolve, reject) => {
                socket.on('open', () => socket.send('WS-PROXY-OK'));
                socket.on('message', data => resolve(data.toString()));
                socket.on('error', reject);
            });
            expect(echoed).toBe('WS-PROXY-OK');
        } finally {
            socket.terminate();
            agent?.destroy();
        }
    });
});
