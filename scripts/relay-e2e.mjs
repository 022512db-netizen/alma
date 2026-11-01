#!/usr/bin/env node
// End-to-end test for the mobile relay tunnel:
//
//   fake backend (http+ws)  <--  MobileRelayClient (agent)  -->  relay-server  <--  this script (phone)
//
// Verifies through the relay: plain JSON, header passthrough, SSE streams
// incrementally (not buffered), large binary bodies survive intact, WebSocket
// echo round-trips text+binary, and bad connect codes are rejected.
//
// Run: pnpm tsx scripts/relay-e2e.mjs
//      pnpm tsx scripts/relay-e2e.mjs http://127.0.0.1:18790   # external relay
//        (e.g. `wrangler dev` in relay-server/cloudflare, or a deployed URL)

import { spawn } from 'node:child_process';
import { createServer } from 'node:http';
import { createHash, randomBytes } from 'node:crypto';
import { setTimeout as sleep } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import { WebSocketServer, WebSocket } from 'ws';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const EXTERNAL_RELAY = process.argv[2] ? process.argv[2].replace(/\/+$/, '') : null;
const RELAY_PORT = 18787;
const BACKEND_PORT = 23177;
const CODE = randomBytes(32).toString('base64url');
const RELAY_ORIGIN = EXTERNAL_RELAY || `http://127.0.0.1:${RELAY_PORT}`;
const RELAY_WS_ORIGIN = RELAY_ORIGIN.replace(/^http/, 'ws');
const RELAY_BASE = `${RELAY_ORIGIN}/c/${CODE}`;

let failures = 0;
const check = (name, ok, detail = '') => {
    console.log(`${ok ? '  ✓' : '  ✗'} ${name}${ok || !detail ? '' : ` — ${detail}`}`);
    if (!ok) failures++;
};

// ---------------------------------------------------------------------------
// 1. Fake backend
// ---------------------------------------------------------------------------
const bigPayload = randomBytes(5 * 1024 * 1024);
let sseClientClosed = false;

const backend = createServer((req, res) => {
    if (req.url === '/api/health') {
        res.writeHead(200, { 'content-type': 'application/json' });
        res.end(JSON.stringify({ ok: true }));
        return;
    }
    if (req.url.startsWith('/api/echo') && req.method === 'POST') {
        const chunks = [];
        req.on('data', c => chunks.push(c));
        req.on('end', () => {
            res.writeHead(200, { 'content-type': 'application/json', 'x-echo-header': req.headers['x-test-header'] || '' });
            res.end(JSON.stringify({ body: Buffer.concat(chunks).toString(), method: req.method, query: req.url }));
        });
        return;
    }
    if (req.url === '/api/sse') {
        res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-cache' });
        let n = 0;
        const timer = setInterval(() => {
            n++;
            res.write(`data: event-${n} t=${Date.now()}\n\n`);
            if (n >= 3) {
                clearInterval(timer);
                res.end();
            }
        }, 250);
        res.on('close', () => {
            clearInterval(timer);
            sseClientClosed = true;
        });
        return;
    }
    if (req.url === '/api/upload' && req.method === 'POST') {
        const hash = createHash('sha256');
        let n = 0;
        req.on('data', c => {
            hash.update(c);
            n += c.length;
        });
        req.on('end', () => {
            res.writeHead(200, { 'content-type': 'application/json' });
            res.end(JSON.stringify({ n, sha: hash.digest('hex') }));
        });
        return;
    }
    if (req.url === '/api/big') {
        res.writeHead(200, { 'content-type': 'application/octet-stream', 'content-length': String(bigPayload.length) });
        res.end(bigPayload);
        return;
    }
    res.writeHead(404).end();
});

const backendWss = new WebSocketServer({ server: backend, path: '/ws/echo' });
backendWss.on('connection', ws => {
    ws.on('message', (data, isBinary) => ws.send(data, { binary: isBinary }));
});

await new Promise(r => backend.listen(BACKEND_PORT, '127.0.0.1', r));
console.log(`[e2e] fake backend on :${BACKEND_PORT}`);

// ---------------------------------------------------------------------------
// 2. Relay server (child process, unless testing an external relay)
// ---------------------------------------------------------------------------
let relay = null;
if (!EXTERNAL_RELAY) {
    relay = spawn(process.execPath, [path.join(ROOT, 'relay-server', 'index.mjs')], {
        env: { ...process.env, PORT: String(RELAY_PORT), HOST: '127.0.0.1' },
        stdio: ['ignore', 'pipe', 'pipe'],
    });
    relay.stdout.on('data', d => process.stdout.write(`[relay] ${d}`));
    relay.stderr.on('data', d => process.stderr.write(`[relay!] ${d}`));
}

for (let i = 0; i < 50; i++) {
    try {
        const res = await fetch(`${RELAY_ORIGIN}/healthz`);
        if (res.ok) break;
    } catch {}
    await sleep(100);
}

// ---------------------------------------------------------------------------
// 3. Agent (the actual desktop-side tunnel code)
// ---------------------------------------------------------------------------
const { MobileRelayClient } = await import(path.join(ROOT, 'electron', 'mobile-relay-client.ts'));
const agent = new MobileRelayClient({
    serverUrl: RELAY_ORIGIN,
    connectCode: CODE,
    localPort: BACKEND_PORT,
    deviceName: 'e2e-desktop',
});
agent.start();

for (let i = 0; i < 50 && agent.getStatus().state !== 'connected'; i++) await sleep(100);
check('agent connects and registers', agent.getStatus().state === 'connected', JSON.stringify(agent.getStatus()));

// ---------------------------------------------------------------------------
// 4. Client-side assertions through the relay
// ---------------------------------------------------------------------------
console.log('[e2e] running assertions…');

// Plain JSON
{
    const res = await fetch(`${RELAY_BASE}/api/health`);
    const body = await res.json().catch(() => null);
    check('GET /api/health through relay', res.status === 200 && body?.ok === true, `status=${res.status}`);
}

// Echo: method, body, headers, query survive
{
    const res = await fetch(`${RELAY_BASE}/api/echo?x=1`, {
        method: 'POST',
        headers: { 'content-type': 'application/json', 'x-test-header': 'hello-relay' },
        body: JSON.stringify({ ping: 'pong' }),
    });
    const body = await res.json().catch(() => null);
    check(
        'POST body + headers + query passthrough',
        res.status === 200 && body?.body === '{"ping":"pong"}' && res.headers.get('x-echo-header') === 'hello-relay' && body?.query === '/api/echo?x=1',
        JSON.stringify(body)
    );
}

// SSE streams incrementally: first event must arrive well before the stream ends
{
    const t0 = Date.now();
    const res = await fetch(`${RELAY_BASE}/api/sse`);
    const reader = res.body.getReader();
    let firstChunkAt = 0;
    let text = '';
    for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        if (!firstChunkAt) firstChunkAt = Date.now();
        text += Buffer.from(value).toString();
    }
    const endAt = Date.now();
    const gotAll = text.includes('event-1') && text.includes('event-3');
    const streamed = firstChunkAt - t0 < (EXTERNAL_RELAY ? 2000 : 600) && endAt - firstChunkAt > 300;
    check('SSE arrives incrementally (not buffered)', gotAll && streamed, `first=${firstChunkAt - t0}ms total=${endAt - t0}ms`);
}

// Large binary integrity
{
    const res = await fetch(`${RELAY_BASE}/api/big`);
    const buf = Buffer.from(await res.arrayBuffer());
    const same = buf.length === bigPayload.length && createHash('sha256').update(buf).digest('hex') === createHash('sha256').update(bigPayload).digest('hex');
    check('5MB binary body integrity', same, `len=${buf.length}`);
}

// Uploads: whole inside hreq (protocol 1, ≤ the relay's cap) or streamed
// after it (protocol 2, bigger than protocol 1 allows on Cloudflare).
{
    const relayProto = (await (await fetch(`${RELAY_ORIGIN}/healthz`)).json()).protocol ?? 1;
    const expected = Math.min(relayProto, 2);
    check(`agent speaks the relay's protocol (${expected})`, agent.getProtocol() === expected, `agent=${agent.getProtocol()} relay=${relayProto}`);
    for (const mb of expected >= 2 ? [3, 40] : [3]) {
        const payload = randomBytes(mb * 1024 * 1024);
        const res = await fetch(`${RELAY_BASE}/api/upload`, { method: 'POST', body: payload });
        const body = await res.json().catch(() => ({}));
        check(
            `${mb}MB upload integrity (protocol ${expected})`,
            res.status === 200 && body.n === payload.length && body.sha === createHash('sha256').update(payload).digest('hex'),
            `status=${res.status} n=${body.n}`
        );
    }
}

// WebSocket echo: text + binary
{
    const ws = new WebSocket(`${RELAY_WS_ORIGIN}/c/${CODE}/ws/echo`);
    const received = [];
    const done = new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error('ws timeout')), 5000);
        ws.on('open', () => {
            ws.send('hello-text');
            ws.send(Buffer.from([1, 2, 3, 4, 5]));
        });
        ws.on('message', (data, isBinary) => {
            received.push(isBinary ? Buffer.from(data) : data.toString());
            if (received.length === 2) {
                clearTimeout(timer);
                ws.close();
                resolve();
            }
        });
        ws.on('error', reject);
    });
    try {
        await done;
        const okText = received.includes('hello-text');
        const okBin = received.some(r => Buffer.isBuffer(r) && r.equals(Buffer.from([1, 2, 3, 4, 5])));
        check('WebSocket echo (text + binary)', okText && okBin, JSON.stringify(received.map(String)));
    } catch (e) {
        check('WebSocket echo (text + binary)', false, e.message);
    }
}

// Client abort propagates to backend (SSE cancel)
{
    sseClientClosed = false;
    const controller = new AbortController();
    const res = await fetch(`${RELAY_BASE}/api/sse`, { signal: controller.signal });
    await res.body.getReader().read(); // first chunk
    controller.abort();
    await sleep(EXTERNAL_RELAY ? 2500 : 800);
    check('client abort propagates to backend', sseClientClosed);
}

// Wrong connect code is rejected
{
    const res = await fetch(`${RELAY_ORIGIN}/c/${'x'.repeat(43)}/api/health`);
    check('wrong connect code rejected', res.status === 502, `status=${res.status}`);
}

// Agent replacement: a second agent with the same code takes over
{
    const agent2 = new MobileRelayClient({
        serverUrl: RELAY_ORIGIN,
        connectCode: CODE,
        localPort: BACKEND_PORT,
        deviceName: 'e2e-desktop-2',
    });
    agent2.start();
    for (let i = 0; i < 50 && agent2.getStatus().state !== 'connected'; i++) await sleep(100);
    const res = await fetch(`${RELAY_BASE}/api/health`);
    check('newer agent replaces older (same code)', agent2.getStatus().state === 'connected' && res.status === 200);
    agent2.stop();
}

// ---------------------------------------------------------------------------
// 5. Teardown
// ---------------------------------------------------------------------------
agent.stop();
relay?.kill();
backend.close();
for (const client of backendWss.clients) client.terminate();

console.log(failures === 0 ? '\n[e2e] ALL PASS' : `\n[e2e] ${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
