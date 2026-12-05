#!/usr/bin/env node
// End-to-end test for the ENCRYPTED relay tunnel.
//
//   fake backend  <--  MobileRelayClient (e2e)  --[ciphertext]--  relay  <--[ciphertext]--  RelayE2EClient (phone)
//
// Beyond functional parity with the plaintext tunnel, this asserts the
// security property that matters: every byte the phone puts on the wire to
// the relay is either an ephemeral-key handshake frame or AES-GCM ciphertext
// — the request paths, bodies, headers, and the connect code never appear.
//
// Run: pnpm tsx scripts/relay-e2e-crypto.mjs
//      pnpm tsx scripts/relay-e2e-crypto.mjs https://alma-relay.example.workers.dev

import { spawn } from 'node:child_process';
import { createServer } from 'node:http';
import { createHash, randomBytes } from 'node:crypto';
import { setTimeout as sleep } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import { WebSocketServer, WebSocket as NodeWebSocket } from 'ws';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const EXTERNAL_RELAY = process.argv[2] ? process.argv[2].replace(/\/+$/, '') : null;
const RELAY_PORT = 18795;
const BACKEND_PORT = 23188;
const CODE = randomBytes(32).toString('base64url');
const RELAY_ORIGIN = EXTERNAL_RELAY || `http://127.0.0.1:${RELAY_PORT}`;

let failures = 0;
const check = (name, ok, detail = '') => {
    console.log(`${ok ? '  ✓' : '  ✗'} ${name}${ok || !detail ? '' : ` — ${detail}`}`);
    if (!ok) failures++;
};

// Records every payload the phone sends to the relay, so we can prove the
// relay only ever sees ciphertext.
const egress = [];
class RecordingWebSocket {
    constructor(url) {
        egress.push({ kind: 'url', text: url });
        this._ws = new NodeWebSocket(url, { maxPayload: 256 * 1024 * 1024 });
        this._ws.binaryType = 'arraybuffer';
        this._ws.onopen = ev => this.onopen?.(ev);
        this._ws.onmessage = ev => this.onmessage?.(ev);
        this._ws.onclose = ev => this.onclose?.(ev);
        this._ws.onerror = ev => this.onerror?.(ev);
        this.onopen = this.onmessage = this.onclose = this.onerror = null;
    }
    get readyState() {
        return this._ws.readyState;
    }
    set binaryType(v) {
        this._ws.binaryType = v;
    }
    get binaryType() {
        return this._ws.binaryType;
    }
    send(data) {
        egress.push(typeof data === 'string' ? { kind: 'text', text: data } : { kind: 'binary', bytes: Buffer.from(data instanceof ArrayBuffer ? data : data.buffer || data) });
        this._ws.send(data);
    }
    close(code, reason) {
        this._ws.close(code, reason);
    }
}

// ---------------------------------------------------------------------------
// 1. Fake backend (identical surface to the plaintext harness)
// ---------------------------------------------------------------------------
const bigPayload = randomBytes(3 * 1024 * 1024);
const backend = createServer((req, res) => {
    if (req.url === '/api/health') {
        res.writeHead(200, { 'content-type': 'application/json' });
        res.end(JSON.stringify({ ok: true }));
    } else if (req.url.startsWith('/api/echo') && req.method === 'POST') {
        const chunks = [];
        req.on('data', c => chunks.push(c));
        req.on('end', () => {
            res.writeHead(200, { 'content-type': 'application/json', 'x-echo-header': req.headers['x-test-header'] || '' });
            res.end(JSON.stringify({ body: Buffer.concat(chunks).toString(), query: req.url }));
        });
    } else if (req.url === '/api/sse') {
        res.writeHead(200, { 'content-type': 'text/event-stream' });
        let n = 0;
        const timer = setInterval(() => {
            res.write(`data: event-${++n}\n\n`);
            if (n >= 3) {
                clearInterval(timer);
                res.end();
            }
        }, 200);
        res.on('close', () => clearInterval(timer));
    } else if (req.url === '/api/big') {
        res.writeHead(200, { 'content-type': 'application/octet-stream', 'content-length': String(bigPayload.length) });
        res.end(bigPayload);
    } else {
        res.writeHead(404).end();
    }
});
const backendWss = new WebSocketServer({ server: backend, path: '/ws/echo' });
backendWss.on('connection', ws => ws.on('message', (data, isBinary) => ws.send(data, { binary: isBinary })));
await new Promise(r => backend.listen(BACKEND_PORT, '127.0.0.1', r));

// ---------------------------------------------------------------------------
// 2. Relay (child process unless external)
// ---------------------------------------------------------------------------
let relay = null;
if (!EXTERNAL_RELAY) {
    relay = spawn(process.execPath, [path.join(ROOT, 'relay-server', 'index.mjs')], {
        env: { ...process.env, PORT: String(RELAY_PORT), HOST: '127.0.0.1' },
        stdio: ['ignore', 'ignore', 'inherit'],
    });
}
for (let i = 0; i < 50; i++) {
    try {
        if ((await fetch(`${RELAY_ORIGIN}/healthz`)).ok) break;
    } catch {}
    await sleep(100);
}

// ---------------------------------------------------------------------------
// 3. Desktop agent in E2E mode + phone-side E2E client
// ---------------------------------------------------------------------------
const { MobileRelayClient } = await import(path.join(ROOT, 'electron', 'mobile-relay-client.ts'));
const { RelayE2EClient } = await import(path.join(ROOT, 'shared', 'lib', 'relayE2E', 'client.ts'));

// A gated relay needs a relay token; pass it via RELAY_TOKEN env.
const RELAY_TOKEN = process.env.RELAY_TOKEN || undefined;
const agent = new MobileRelayClient({
    serverUrl: RELAY_ORIGIN,
    connectCode: CODE,
    localPort: BACKEND_PORT,
    deviceName: 'e2e-crypto-desktop',
    e2eEncryption: true,
    registrationKey: RELAY_TOKEN,
});
agent.start();
for (let i = 0; i < 60 && agent.getStatus().state !== 'connected'; i++) await sleep(100);
check('agent registers under routing token', agent.getStatus().state === 'connected', JSON.stringify(agent.getStatus()));

const phone = new RelayE2EClient({ serverUrl: RELAY_ORIGIN, code: CODE, WebSocketImpl: RecordingWebSocket });
try {
    await phone.connect();
    check('E2E handshake completes', phone.getState() === 'ready');
} catch (e) {
    check('E2E handshake completes', false, e.message);
}

console.log('[e2e-crypto] running assertions…');

// Plain JSON
{
    const res = await phone.fetch('/api/health');
    const body = await res.json().catch(() => null);
    check('GET /api/health (encrypted)', res.status === 200 && body?.ok === true);
}

// Echo — body + header + query survive end to end
{
    const res = await phone.fetch('/api/echo?x=1', {
        method: 'POST',
        headers: { 'content-type': 'application/json', 'x-test-header': 'hello-relay' },
        body: JSON.stringify({ ping: 'pong' }),
    });
    const body = await res.json().catch(() => null);
    check(
        'POST body + header + query (encrypted)',
        res.status === 200 && body?.body === '{"ping":"pong"}' && res.headers.get('x-echo-header') === 'hello-relay' && body?.query === '/api/echo?x=1',
        JSON.stringify(body)
    );
}

// SSE still streams incrementally through the encrypted tunnel
{
    const t0 = Date.now();
    const res = await phone.fetch('/api/sse');
    const reader = res.body.getReader();
    let firstAt = 0;
    let text = '';
    for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        if (!firstAt) firstAt = Date.now();
        text += Buffer.from(value).toString();
    }
    const endAt = Date.now();
    check('SSE incremental (encrypted)', text.includes('event-1') && text.includes('event-3') && endAt - firstAt > 250, `first=${firstAt - t0}ms total=${endAt - t0}ms`);
}

// Large binary integrity
{
    const res = await phone.fetch('/api/big');
    const buf = Buffer.from(await res.arrayBuffer());
    check('3MB binary integrity (encrypted)', buf.length === bigPayload.length && createHash('sha256').update(buf).digest('hex') === createHash('sha256').update(bigPayload).digest('hex'));
}

// WebSocket echo through the encrypted tunnel
{
    const ws = phone.openWebSocket('/ws/echo');
    const received = [];
    await new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error('ws timeout')), 6000);
        ws.onopen = () => {
            ws.send('hello-text');
            ws.send(new Uint8Array([9, 8, 7, 6]));
        };
        ws.onmessage = ev => {
            received.push(ev.data);
            if (received.length === 2) {
                clearTimeout(timer);
                ws.close();
                resolve();
            }
        };
        ws.onerror = () => {};
    }).catch(e => check('WebSocket echo (encrypted)', false, e.message));
    const okText = received.includes('hello-text');
    const okBin = received.some(r => {
        const b = r instanceof ArrayBuffer ? new Uint8Array(r) : r;
        return b?.length === 4 && b[0] === 9 && b[3] === 6;
    });
    if (received.length) check('WebSocket echo text + binary (encrypted)', okText && okBin, JSON.stringify(received.map(r => (typeof r === 'string' ? r : 'bin'))));
}

// THE security assertion: nothing sensitive is visible to the relay.
{
    const markers = ['/api/echo', '/api/health', '/api/big', '/ws/echo', 'hello-relay', 'pong', 'event-1', 'hello-text', CODE];
    let leaked = null;
    for (const rec of egress) {
        const hay = rec.kind === 'binary' ? rec.bytes.toString('latin1') : rec.text;
        for (const marker of markers) {
            if (hay.includes(marker)) {
                leaked = `${marker} in ${rec.kind}`;
                break;
            }
        }
        if (leaked) break;
    }
    const binaryCount = egress.filter(e => e.kind === 'binary').length;
    check('relay sees only ciphertext (no plaintext markers leaked)', leaked === null, leaked || '');
    check('data actually flowed as AEAD binary frames', binaryCount >= 5, `binaryFrames=${binaryCount}`);
    check('connect code never sent to relay', !egress.some(e => (e.kind === 'text' ? e.text : e.kind === 'url' ? e.text : e.bytes.toString('latin1')).includes(CODE)));
}

// Wrong code → handshake authentication fails (MITM / bad pairing rejected)
{
    const badPhone = new RelayE2EClient({ serverUrl: RELAY_ORIGIN, code: randomBytes(32).toString('base64url'), WebSocketImpl: NodeWebSocket });
    let rejected = false;
    try {
        await badPhone.connect();
    } catch {
        rejected = true;
    }
    // Different code → different routing token → no agent there at all, OR
    // (astronomically unlikely collision) handshake auth fails. Either way the
    // client must not reach 'ready'.
    check('wrong code cannot establish a session', rejected || badPhone.getState() !== 'ready');
    badPhone.close();
}

// ---------------------------------------------------------------------------
// 4. Teardown
// ---------------------------------------------------------------------------
phone.close();
agent.stop();
relay?.kill();
backend.close();
for (const c of backendWss.clients) c.terminate();

console.log(failures === 0 ? '\n[e2e-crypto] ALL PASS' : `\n[e2e-crypto] ${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
