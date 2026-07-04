#!/usr/bin/env node
// Verifies the community-account gate on the Cloudflare relay:
//
//   community API mints an HS256 relay token  →  desktop presents it as the
//   register `key`  →  relay accepts only valid, unexpired, correct-audience
//   tokens signed with the shared RELAY_TOKEN_SECRET.
//
// The token signer here is byte-for-byte the community API's signer
// (community-api/src/routes/relay.ts). Runs the real MobileRelayClient against
// a local wrangler dev of the relay with the secret injected.
//
// Run: pnpm tsx scripts/relay-auth-e2e.mjs

import { spawn } from 'node:child_process';
import { createServer } from 'node:http';
import { createHmac, randomBytes } from 'node:crypto';
import { setTimeout as sleep } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const RELAY_PORT = 18796;
const BACKEND_PORT = 23199;
const SECRET = randomBytes(32).toString('hex');
const WRANGLER = path.join(process.env.HOME, '.npm/_npx/32026684e21afda6/node_modules/wrangler/bin/wrangler.js');

let failures = 0;
const check = (name, ok, detail = '') => {
    console.log(`${ok ? '  ✓' : '  ✗'} ${name}${ok || !detail ? '' : ` — ${detail}`}`);
    if (!ok) failures++;
};

const b64url = buf => Buffer.from(buf).toString('base64').replace(/=/g, '').replace(/\+/g, '-').replace(/\//g, '_');

// Byte-identical to community-api/src/routes/relay.ts signRelayToken.
function mintToken(claims, secret = SECRET) {
    const header = b64url(JSON.stringify({ alg: 'HS256', typ: 'JWT' }));
    const body = b64url(JSON.stringify(claims));
    const sig = b64url(createHmac('sha256', secret).update(`${header}.${body}`).digest());
    return `${header}.${body}.${sig}`;
}

const now = Math.floor(Date.now() / 1000);
const validToken = mintToken({ sub: 'user-1', email: 'a@b.c', aud: 'alma-relay', iat: now, exp: now + 3600 });
const expiredToken = mintToken({ sub: 'user-1', email: 'a@b.c', aud: 'alma-relay', iat: now - 7200, exp: now - 3600 });
const wrongAudToken = mintToken({ sub: 'user-1', email: 'a@b.c', aud: 'something-else', iat: now, exp: now + 3600 });
const wrongSecretToken = mintToken({ sub: 'user-1', email: 'a@b.c', aud: 'alma-relay', iat: now, exp: now + 3600 }, randomBytes(32).toString('hex'));

// Minimal backend so a valid registration can also serve a request.
const backend = createServer((req, res) => {
    if (req.url === '/api/health') {
        res.writeHead(200, { 'content-type': 'application/json' });
        res.end(JSON.stringify({ ok: true }));
    } else {
        res.writeHead(404).end();
    }
});
await new Promise(r => backend.listen(BACKEND_PORT, '127.0.0.1', r));

// Relay with the account gate turned on.
const relay = spawn(process.execPath, [WRANGLER, 'dev', '--port', String(RELAY_PORT), '--local', '--var', `RELAY_TOKEN_SECRET:${SECRET}`], {
    cwd: path.join(ROOT, 'relay-server', 'cloudflare'),
    stdio: ['ignore', 'ignore', 'inherit'],
});
for (let i = 0; i < 80; i++) {
    try {
        if ((await fetch(`http://127.0.0.1:${RELAY_PORT}/healthz`)).ok) break;
    } catch {}
    await sleep(150);
}

const { MobileRelayClient } = await import(path.join(ROOT, 'electron', 'mobile-relay-client.ts'));

async function tryRegister(label, token, expectConnected) {
    const code = randomBytes(32).toString('base64url');
    const agent = new MobileRelayClient({
        serverUrl: `http://127.0.0.1:${RELAY_PORT}`,
        connectCode: code,
        registrationKey: token,
        localPort: BACKEND_PORT,
        deviceName: `auth-test-${label}`,
    });
    agent.start();
    // Give it time to connect + register (or be rejected).
    for (let i = 0; i < 40; i++) {
        const s = agent.getStatus().state;
        if (s === 'connected') break;
        await sleep(100);
    }
    const state = agent.getStatus().state;
    const connected = state === 'connected';
    check(`${label}: ${expectConnected ? 'accepted' : 'rejected'}`, connected === expectConnected, `state=${state}`);
    // For the accepted case, prove the tunnel actually works.
    if (expectConnected && connected) {
        const routingToken = code; // e2e off → path uses the code directly
        const res = await fetch(`http://127.0.0.1:${RELAY_PORT}/c/${routingToken}/api/health`).catch(() => null);
        const body = res && res.ok ? await res.json().catch(() => null) : null;
        check(`${label}: tunnel serves a request`, body?.ok === true, res ? `status=${res.status}` : 'no response');
    }
    agent.stop();
    await sleep(200);
}

console.log('[auth-e2e] testing the community-account gate…');
await tryRegister('valid-token', validToken, true);
await tryRegister('no-token', undefined, false);
await tryRegister('expired-token', expiredToken, false);
await tryRegister('wrong-audience', wrongAudToken, false);
await tryRegister('wrong-secret', wrongSecretToken, false);
await tryRegister('garbage-token', 'not-a-jwt', false);

relay.kill();
backend.close();

console.log(failures === 0 ? '\n[auth-e2e] ALL PASS' : `\n[auth-e2e] ${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
