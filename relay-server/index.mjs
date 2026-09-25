#!/usr/bin/env node
// Alma Mobile Relay Server
//
// A self-hostable reverse tunnel that lets the Alma mobile app reach a
// desktop Alma backend from anywhere:
//
//   desktop (agent)  --outbound WSS-->  relay  <--HTTPS/WSS--  phone (client)
//
// The desktop dials OUT to this server and registers with the SHA-256 hash
// of its connect code. Phones talk plain HTTP/WebSocket to
// `https://relay.host/c/<code>/...`; the relay hashes the code from the URL,
// finds the matching agent, and tunnels the request over the agent socket.
// The relay never stores codes — only their hashes, in memory.
//
// Wire protocol (JSON text frames on the agent socket, binary as base64):
//   agent -> relay : {t:'register', tokenHash, name?, ver?, key?}
//   relay -> agent : {t:'registered'} | {t:'error', message}
//   relay -> agent : {t:'hreq',  id, method, path, headers, b?}     HTTP request (b = base64 body)
//   agent -> relay : {t:'hres',  id, status, headers}               response head
//   agent -> relay : {t:'hchunk',id, b}                             response body chunk
//   agent -> relay : {t:'hend',  id} | {t:'herr', id, message}
//   relay -> agent : {t:'hcancel', id}                              client went away
//   relay -> agent : {t:'wopen', id, path}                          client opened a WebSocket
//   agent -> relay : {t:'wopened', id} | {t:'werr', id, message}
//   both  ->       : {t:'wmsg', id, s?}|{t:'wmsg', id, b?}          text / binary message
//   both  ->       : {t:'wclose', id, code?, reason?}
//   agent -> relay : {t:'push', id, notifications:[{token, environment, collapseId?, payload}]}
//                                                                   phone notifications via APNs (apns.mjs)
//   relay -> agent : {t:'pushed', id, results:[{token, status, reason?}]} | {t:'pushed', id, unsupported:true}
//
// Env:
//   PORT                   listen port (default 8787)
//   HOST                   bind address (default 0.0.0.0)
//   RELAY_REGISTRATION_KEY optional shared secret agents must present to register
//   TURN_URLS / TURN_SECRET   optional: mint TURN credentials at POST /turn for the
//                             phone<->desktop WebRTC browser stream (coturn
//                             static-auth-secret; TURN_TTL seconds, default 12h)
//   APNS_KEY_FILE          path to the APNs auth key (.p8) — enables phone notifications
//   APNS_KEY               the same key inline (PEM), if you'd rather not mount a file
//   APNS_KEY_ID            the key's id (10 chars)
//   APNS_TEAM_ID           Apple developer team id
//   APNS_TOPIC             bundle id the pushes are addressed to (default me.yetone.alma)
//
// Run behind a TLS-terminating proxy (Caddy / nginx / Cloudflare) in production.

import { createServer } from 'node:http';
import { connect as http2Connect, constants as http2Constants } from 'node:http2';
import { createHash, createHmac, timingSafeEqual } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { WebSocketServer, WebSocket } from 'ws';
import { apnsSignerFromEnv, apnsTopic, apnsHost, apnsRequestHeaders, clampBatch, validateNotification, resultFromResponse } from './apns.mjs';

const PORT = Number(process.env.PORT || 8787);
const HOST = process.env.HOST || '0.0.0.0';
const REGISTRATION_KEY = process.env.RELAY_REGISTRATION_KEY || '';

// APNs: optional. With no key the relay answers `unsupported` and the
// desktop stops asking. The key is read once at startup and never logged.
const apnsEnv = {
    ...process.env,
    APNS_KEY: process.env.APNS_KEY || (process.env.APNS_KEY_FILE ? readFileSync(process.env.APNS_KEY_FILE, 'utf8') : ''),
};
let apnsSigner = null;
try {
    apnsSigner = apnsSignerFromEnv(apnsEnv);
} catch (err) {
    console.error('[relay] APNs key misconfigured:', err instanceof Error ? err.message : err);
}
const APNS_TOPIC = apnsTopic(apnsEnv);

/** One notification over a fresh HTTP/2 session (Node's fetch is HTTP/1.1 only). */
function apnsPostHttp2(host, path, headers, body) {
    return new Promise((resolve, reject) => {
        const session = http2Connect(`https://${host}`);
        const finish = fn => value => {
            session.close();
            fn(value);
        };
        session.on('error', finish(reject));
        const req = session.request({ ...headers, [http2Constants.HTTP2_HEADER_METHOD]: 'POST', [http2Constants.HTTP2_HEADER_PATH]: path });
        let status = 0;
        const chunks = [];
        req.on('response', h => {
            status = Number(h[http2Constants.HTTP2_HEADER_STATUS] || 0);
        });
        req.on('data', c => chunks.push(c));
        req.on(
            'end',
            finish(() => resolve({ status, body: Buffer.concat(chunks).toString('utf8') }))
        );
        req.on('error', finish(reject));
        req.setTimeout(15_000, () => req.close(http2Constants.NGHTTP2_CANCEL));
        req.end(body);
    });
}

async function sendPushBatch(notifications) {
    const results = [];
    for (const n of clampBatch(notifications)) {
        const invalid = validateNotification(n);
        if (invalid) {
            results.push({ token: typeof n?.token === 'string' ? n.token : '', status: 400, reason: invalid });
            continue;
        }
        try {
            const auth = await apnsSigner.token();
            const { status, body } = await apnsPostHttp2(
                apnsHost(n.environment),
                `/3/device/${n.token}`,
                apnsRequestHeaders(auth, APNS_TOPIC, n),
                JSON.stringify(n.payload)
            );
            results.push({ token: n.token, ...resultFromResponse(status, body) });
        } catch (err) {
            results.push({ token: n.token, status: 0, reason: err instanceof Error ? err.message : String(err) });
        }
    }
    return results;
}
const MAX_BODY = 128 * 1024 * 1024; // 128 MB request body cap
const HEAD_TIMEOUT_MS = 120_000; // waiting for the agent to answer
const PING_INTERVAL_MS = 30_000;

/** tokenHash (sha256 hex of connect code) -> Agent */
const agents = new Map();

const sha256 = s => createHash('sha256').update(s).digest('hex');

// TURN REST API credentials (username "<expiry>:<id>", credential =
// base64(HMAC-SHA1(secret, username))) for the coturn named in TURN_URLS.
const TURN_URLS = String(process.env.TURN_URLS || '')
    .split(',')
    .map(s => s.trim())
    .filter(Boolean);
const TURN_SECRET = process.env.TURN_SECRET || '';
function turnCredentials(subject) {
    if (TURN_URLS.length === 0 || !TURN_SECRET) return null;
    const ttl = Math.min(86400, Math.max(300, Number(process.env.TURN_TTL) || 43200));
    const expiresAt = Math.floor(Date.now() / 1000) + ttl;
    const username = `${expiresAt}:${sha256(subject || 'anon').slice(0, 12)}`;
    const credential = createHmac('sha1', TURN_SECRET).update(username).digest('base64');
    return { iceServers: [{ urls: TURN_URLS, username, credential }], ttl, expiresAt };
}

const safeEqual = (a, b) => {
    const ba = Buffer.from(String(a));
    const bb = Buffer.from(String(b));
    return ba.length === bb.length && timingSafeEqual(ba, bb);
};

class Agent {
    constructor(ws, tokenHash, name) {
        this.ws = ws;
        this.tokenHash = tokenHash;
        this.name = name || 'desktop';
        this.nextId = 1;
        /** id -> {res, headSent, timer} for in-flight HTTP requests */
        this.http = new Map();
        /** id -> {client, opened, queue} for bridged WebSockets */
        this.sockets = new Map();
        this.isAlive = true;
    }

    send(frame) {
        if (this.ws.readyState === WebSocket.OPEN) {
            this.ws.send(JSON.stringify(frame));
        }
    }

    id(prefix) {
        return `${prefix}${this.nextId++}`;
    }

    destroy() {
        for (const [id, entry] of this.http) {
            clearTimeout(entry.timer);
            if (!entry.headSent) {
                respondJson(entry.res, 502, { error: 'Desktop disconnected from relay' });
            } else {
                entry.res.destroy();
            }
            this.http.delete(id);
        }
        for (const [id, bridge] of this.sockets) {
            try {
                bridge.client.close(1012, 'Desktop disconnected');
            } catch {}
            this.sockets.delete(id);
        }
    }
}

function respondJson(res, status, obj) {
    if (res.headersSent) {
        res.destroy();
        return;
    }
    res.writeHead(status, { 'content-type': 'application/json', 'access-control-allow-origin': '*' });
    res.end(JSON.stringify(obj));
}

/** Parse /c/<code>/rest?query -> {code, rest} or null. Never log the code. */
function parseClientPath(url) {
    const m = /^\/c\/([A-Za-z0-9_-]{16,128})(\/.*)?$/.exec(url);
    if (!m) return null;
    return { code: m[1], rest: m[2] || '/' };
}

// ---------------------------------------------------------------------------
// HTTP handling
// ---------------------------------------------------------------------------

const server = createServer((req, res) => {
    if (req.url === '/healthz') {
        res.writeHead(200, { 'content-type': 'application/json' });
        res.end(JSON.stringify({ ok: true, agents: agents.size }));
        return;
    }


    if (req.url === '/turn' || (req.url || '').startsWith('/turn?')) {
        if (req.method !== 'POST' && req.method !== 'GET') {
            respondJson(res, 405, { error: 'Method not allowed' });
            return;
        }
        const bearer = String(req.headers.authorization || '').replace(/^Bearer\s+/i, '').trim();
        if (REGISTRATION_KEY && bearer !== REGISTRATION_KEY) {
            respondJson(res, 401, { error: 'Registration key required' });
            return;
        }
        const creds = turnCredentials(bearer);
        if (!creds) {
            respondJson(res, 404, { error: 'TURN not configured on this relay' });
            return;
        }
        respondJson(res, 200, creds);
        return;
    }

    const parsed = parseClientPath(req.url || '');
    if (!parsed) {
        respondJson(res, 404, { error: 'Not found' });
        return;
    }

    const agent = agents.get(sha256(parsed.code));
    if (!agent) {
        respondJson(res, 502, { error: 'Desktop is offline or the connect code is invalid' });
        return;
    }

    const chunks = [];
    let size = 0;
    let aborted = false;

    req.on('data', chunk => {
        size += chunk.length;
        if (size > MAX_BODY) {
            aborted = true;
            respondJson(res, 413, { error: 'Request body too large' });
            req.destroy();
            return;
        }
        chunks.push(chunk);
    });

    req.on('end', () => {
        if (aborted) return;
        const id = agent.id('h');
        const headers = { ...req.headers };
        delete headers.host;
        delete headers.connection;
        delete headers['content-length'];
        delete headers['accept-encoding']; // agent requests identity to keep lengths honest

        const timer = setTimeout(() => {
            const entry = agent.http.get(id);
            if (entry && !entry.headSent) {
                agent.http.delete(id);
                agent.send({ t: 'hcancel', id });
                respondJson(res, 504, { error: 'Desktop did not respond in time' });
            }
        }, HEAD_TIMEOUT_MS);

        agent.http.set(id, { res, headSent: false, timer });

        res.on('close', () => {
            if (agent.http.has(id)) {
                agent.http.delete(id);
                clearTimeout(timer);
                agent.send({ t: 'hcancel', id });
            }
        });

        const body = chunks.length ? Buffer.concat(chunks) : null;
        agent.send({
            t: 'hreq',
            id,
            method: req.method,
            path: parsed.rest,
            headers,
            b: body ? body.toString('base64') : undefined,
        });
    });

    req.on('error', () => {});
});

// ---------------------------------------------------------------------------
// WebSocket handling — one WSS in noServer mode for both /agent and /c/... paths
// ---------------------------------------------------------------------------

const wss = new WebSocketServer({ noServer: true, maxPayload: 256 * 1024 * 1024 });

server.on('upgrade', (req, socket, head) => {
    const url = req.url || '';
    if (url === '/agent' || url.startsWith('/agent?')) {
        wss.handleUpgrade(req, socket, head, ws => handleAgent(ws));
        return;
    }
    const parsed = parseClientPath(url);
    if (parsed) {
        const agent = agents.get(sha256(parsed.code));
        if (!agent) {
            socket.write('HTTP/1.1 502 Bad Gateway\r\n\r\n');
            socket.destroy();
            return;
        }
        wss.handleUpgrade(req, socket, head, ws => handleClientSocket(ws, agent, parsed.rest));
        return;
    }
    socket.destroy();
});

function handleAgent(ws) {
    let agent = null;

    ws.on('message', data => {
        let frame;
        try {
            frame = JSON.parse(data.toString());
        } catch {
            return;
        }

        if (frame.t === 'register') {
            if (REGISTRATION_KEY && !safeEqual(frame.key || '', REGISTRATION_KEY)) {
                ws.send(JSON.stringify({ t: 'error', message: 'Invalid registration key' }));
                ws.close(4003, 'Invalid registration key');
                return;
            }
            if (typeof frame.tokenHash !== 'string' || !/^[a-f0-9]{64}$/.test(frame.tokenHash)) {
                ws.send(JSON.stringify({ t: 'error', message: 'Invalid token hash' }));
                ws.close(4002, 'Invalid token hash');
                return;
            }
            const existing = agents.get(frame.tokenHash);
            if (existing) {
                existing.destroy();
                try {
                    existing.ws.close(4000, 'Replaced by a newer connection');
                } catch {}
            }
            agent = new Agent(ws, frame.tokenHash, frame.name);
            agents.set(frame.tokenHash, agent);
            ws.send(JSON.stringify({ t: 'registered' }));
            console.log(`[relay] agent registered (${agent.name}); agents=${agents.size}`);
            return;
        }

        if (!agent) return;

        switch (frame.t) {
            case 'push': {
                const id = String(frame.id || '');
                if (!apnsSigner) {
                    agent.send({ t: 'pushed', id, unsupported: true });
                    return;
                }
                sendPushBatch(frame.notifications).then(results => {
                    const failed = results.filter(r => r.status !== 200);
                    if (failed.length)
                        console.warn(
                            `[relay] push: ${failed.length}/${results.length} rejected`,
                            failed.map(r => r.reason || r.status)
                        );
                    else console.log(`[relay] push: ${results.length} delivered`);
                    agent.send({ t: 'pushed', id, results });
                });
                return;
            }
            case 'hres': {
                const entry = agent.http.get(frame.id);
                if (!entry) {
                    agent.send({ t: 'hcancel', id: frame.id });
                    return;
                }
                clearTimeout(entry.timer);
                entry.headSent = true;
                const headers = { ...(frame.headers || {}) };
                delete headers.connection;
                delete headers['keep-alive'];
                delete headers['transfer-encoding'];
                try {
                    entry.res.writeHead(frame.status || 200, headers);
                } catch {
                    agent.http.delete(frame.id);
                    agent.send({ t: 'hcancel', id: frame.id });
                }
                break;
            }
            case 'hchunk': {
                const entry = agent.http.get(frame.id);
                if (!entry) return;
                try {
                    entry.res.write(Buffer.from(frame.b || '', 'base64'));
                } catch {}
                break;
            }
            case 'hend': {
                const entry = agent.http.get(frame.id);
                if (!entry) return;
                agent.http.delete(frame.id);
                try {
                    entry.res.end();
                } catch {}
                break;
            }
            case 'herr': {
                const entry = agent.http.get(frame.id);
                if (!entry) return;
                agent.http.delete(frame.id);
                clearTimeout(entry.timer);
                if (!entry.headSent) {
                    respondJson(entry.res, 502, { error: frame.message || 'Upstream error' });
                } else {
                    entry.res.destroy();
                }
                break;
            }
            case 'wopened': {
                const bridge = agent.sockets.get(frame.id);
                if (!bridge) {
                    agent.send({ t: 'wclose', id: frame.id, code: 1000 });
                    return;
                }
                bridge.opened = true;
                for (const queued of bridge.queue) agent.send(queued);
                bridge.queue = [];
                break;
            }
            case 'werr': {
                const bridge = agent.sockets.get(frame.id);
                if (!bridge) return;
                agent.sockets.delete(frame.id);
                try {
                    bridge.client.close(1011, 'Desktop could not open the socket');
                } catch {}
                break;
            }
            case 'wmsg': {
                const bridge = agent.sockets.get(frame.id);
                if (!bridge || bridge.client.readyState !== WebSocket.OPEN) return;
                if (typeof frame.s === 'string') bridge.client.send(frame.s);
                else if (typeof frame.b === 'string') bridge.client.send(Buffer.from(frame.b, 'base64'));
                break;
            }
            case 'wclose': {
                const bridge = agent.sockets.get(frame.id);
                if (!bridge) return;
                agent.sockets.delete(frame.id);
                try {
                    bridge.client.close(sanitizeCloseCode(frame.code), String(frame.reason || ''));
                } catch {}
                break;
            }
        }
    });

    ws.on('pong', () => {
        if (agent) agent.isAlive = true;
    });

    ws.on('close', () => {
        if (agent && agents.get(agent.tokenHash) === agent) {
            agents.delete(agent.tokenHash);
            agent.destroy();
            console.log(`[relay] agent disconnected (${agent.name}); agents=${agents.size}`);
        }
    });

    ws.on('error', () => {});
}

function handleClientSocket(clientWs, agent, path) {
    const id = agent.id('w');
    const bridge = { client: clientWs, opened: false, queue: [] };
    agent.sockets.set(id, bridge);
    agent.send({ t: 'wopen', id, path });

    clientWs.on('message', (data, isBinary) => {
        const frame = isBinary ? { t: 'wmsg', id, b: Buffer.from(data).toString('base64') } : { t: 'wmsg', id, s: data.toString() };
        if (bridge.opened) agent.send(frame);
        else bridge.queue.push(frame);
    });

    clientWs.on('close', (code, reason) => {
        if (agent.sockets.has(id)) {
            agent.sockets.delete(id);
            agent.send({ t: 'wclose', id, code: sanitizeCloseCode(code), reason: reason?.toString() });
        }
    });

    clientWs.on('error', () => {});
}

function sanitizeCloseCode(code) {
    const n = Number(code);
    if (n === 1000 || (n >= 3000 && n <= 4999)) return n;
    return 1000;
}

// Terminate dead agent connections
setInterval(() => {
    for (const agent of agents.values()) {
        if (!agent.isAlive) {
            try {
                agent.ws.terminate();
            } catch {}
            continue;
        }
        agent.isAlive = false;
        try {
            agent.ws.ping();
        } catch {}
    }
}, PING_INTERVAL_MS);

server.listen(PORT, HOST, () => {
    console.log(`[relay] Alma relay server listening on ${HOST}:${PORT}${REGISTRATION_KEY ? ' (registration key required)' : ''}`);
});
