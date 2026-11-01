// Alma Mobile Relay — Cloudflare Workers + Durable Objects edition.
//
// Same reverse-tunnel wire protocol as relay-server/index.mjs (the Node
// edition); see that file for the frame reference. One Durable Object per
// desktop, named by sha256(connectCode):
//
//   desktop agent ──WSS /agent?th=<sha256>──▶ TunnelDO ◀── /c/<code>/* ── phone
//
// Both the agent socket and bridged client sockets are server-accepted via
// the WebSocket Hibernation API, so an idle pairing costs ~nothing: the
// runtime auto-answers the agent's keepalive pings without waking the DO.
//
// Free-plan friendly: SQLite-backed DO class, no storage writes on the hot
// path. Optional agent-registration gate via the RELAY_REGISTRATION_KEY
// secret (wrangler secret put RELAY_REGISTRATION_KEY).

import { DurableObject } from 'cloudflare:workers';
import { apnsSignerFromEnv, apnsTopic, sendWithFetch } from '../../apns.mjs';

const HEAD_TIMEOUT_MS = 120_000;
const MAX_BODY = 24 * 1024 * 1024; // keep hreq frames well under the 32 MiB WS message cap

const json = (status, obj) =>
    new Response(JSON.stringify(obj), { status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' } });

async function sha256hex(text) {
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text));
    return [...new Uint8Array(digest)].map(b => b.toString(16).padStart(2, '0')).join('');
}

// Verify a relay access token (HS256 JWT minted by the community API with
// RELAY_TOKEN_SECRET). Returns its claims if valid + unexpired + correct
// audience, else null. Constant-time signature compare.
const RELAY_AUDIENCE = 'alma-relay';
async function verifyRelayToken(token, secret) {
    try {
        const parts = token.split('.');
        if (parts.length !== 3) return null;
        const enc = new TextEncoder();
        const key = await crypto.subtle.importKey('raw', enc.encode(secret), { name: 'HMAC', hash: 'SHA-256' }, false, ['verify']);
        const b64uToBytes = s => {
            const p = s.replace(/-/g, '+').replace(/_/g, '/');
            const bin = atob(p + '='.repeat((4 - (p.length % 4)) % 4));
            const out = new Uint8Array(bin.length);
            for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
            return out;
        };
        const ok = await crypto.subtle.verify('HMAC', key, b64uToBytes(parts[2]), enc.encode(`${parts[0]}.${parts[1]}`));
        if (!ok) return null;
        const claims = JSON.parse(new TextDecoder().decode(b64uToBytes(parts[1])));
        if (claims.aud !== RELAY_AUDIENCE) return null;
        if (typeof claims.exp === 'number' && claims.exp < Math.floor(Date.now() / 1000)) return null;
        if (!claims.sub) return null;
        return claims;
    } catch {
        return null;
    }
}

function b64encode(bytes) {
    let binary = '';
    const chunk = 0x8000;
    for (let i = 0; i < bytes.length; i += chunk) {
        binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
    }
    return btoa(binary);
}

function b64decode(text) {
    const binary = atob(text);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    return bytes;
}

// ---------------------------------------------------------------------------
// TURN credentials for the phone<->desktop WebRTC browser stream. The relay
// only mints them (TURN REST API: username "<expiry>:<id>", credential =
// base64(HMAC-SHA1(secret, username))); the media itself never touches the
// Worker. Configure with TURN_URLS (comma-separated turn:/stun: URLs) and the
// coturn static-auth-secret as the TURN_SECRET secret; unset = 404.
// ---------------------------------------------------------------------------
async function turnCredentials(env, subject) {
    const urls = String(env.TURN_URLS || '')
        .split(',')
        .map(s => s.trim())
        .filter(Boolean);
    if (urls.length === 0 || !env.TURN_SECRET) return null;
    const ttl = Math.min(86400, Math.max(300, Number(env.TURN_TTL) || 43200));
    const expiresAt = Math.floor(Date.now() / 1000) + ttl;
    // The id is only for coturn's per-user quota; never the account itself.
    const id = (await sha256hex(String(subject || 'anon'))).slice(0, 12);
    const username = `${expiresAt}:${id}`;
    const key = await crypto.subtle.importKey('raw', new TextEncoder().encode(env.TURN_SECRET), { name: 'HMAC', hash: 'SHA-1' }, false, ['sign']);
    const mac = new Uint8Array(await crypto.subtle.sign('HMAC', key, new TextEncoder().encode(username)));
    return { iceServers: [{ urls, username, credential: b64encode(mac) }], ttl, expiresAt };
}

export default {
    async fetch(request, env) {
        const url = new URL(request.url);

        if (url.pathname === '/healthz') {
            return json(200, { ok: true, edition: 'cloudflare' });
        }

        if (url.pathname === '/turn') {
            if (request.method !== 'POST' && request.method !== 'GET') return json(405, { error: 'Method not allowed' });
            const bearer = (request.headers.get('authorization') || '').replace(/^Bearer\s+/i, '').trim();
            let subject = 'anon';
            if (env.RELAY_TOKEN_SECRET) {
                const claims = await verifyRelayToken(bearer, env.RELAY_TOKEN_SECRET);
                if (!claims) return json(401, { error: 'Relay token required' });
                subject = String(claims.sub);
            } else if (env.RELAY_REGISTRATION_KEY && bearer !== env.RELAY_REGISTRATION_KEY) {
                return json(401, { error: 'Registration key required' });
            }
            const creds = await turnCredentials(env, subject);
            if (!creds) return json(404, { error: 'TURN not configured on this relay' });
            return json(200, creds);
        }

        if (url.pathname === '/agent') {
            if ((request.headers.get('upgrade') || '').toLowerCase() !== 'websocket') {
                return json(426, { error: 'WebSocket upgrade required' });
            }
            const th = url.searchParams.get('th') || request.headers.get('x-alma-token-hash') || '';
            if (!/^[a-f0-9]{64}$/.test(th)) {
                return json(400, { error: 'Missing or invalid token hash (th)' });
            }
            const stub = tunnelFor(env, th);
            const fwd = new Request('https://tunnel/agent', request);
            fwd.headers.set('x-alma-tunnel-role', 'agent');
            return stub.fetch(fwd);
        }

        const m = /^\/c\/([A-Za-z0-9_-]{16,128})(\/.*)?$/.exec(url.pathname);
        if (!m) return json(404, { error: 'Not found' });

        const th = await sha256hex(m[1]);
        const forward = req => {
            const fwd = new Request(`https://tunnel${m[2] || '/'}${url.search}`, req);
            fwd.headers.set('x-alma-tunnel-role', 'client');
            return fwd;
        };
        // A desktop that has not redialled since the move to Asia-Pacific is
        // still on its old tunnel (hibernated sockets survive a deploy), so
        // a tunnel with no desktop falls back to the old one. Desktops move
        // over by themselves the next time they reconnect.
        const fallback = request.clone();
        const response = await tunnelFor(env, th).fetch(forward(request));
        if (response.status !== 502) return response;
        return legacyTunnelFor(env, th).fetch(forward(fallback));
    },
};

/**
 * A Durable Object stays in the region it was first created in. The original
 * ones were created wherever the desktop first dialled in from, which behind a
 * proxy put a phone in Asia on the far side of the world for every request.
 * Tunnels hold no storage, so they are simply renamed into a new set placed in
 * Asia-Pacific, where the phones are.
 */
function tunnelFor(env, th) {
    return env.TUNNEL.get(env.TUNNEL.idFromName(`apac:${th}`), { locationHint: 'apac' });
}

function legacyTunnelFor(env, th) {
    return env.TUNNEL.getByName(th);
}

export class TunnelDO extends DurableObject {
    constructor(ctx, env) {
        super(ctx, env);
        // In-memory only: every entry belongs to a live request/socket, and
        // the DO cannot hibernate while one is active.
        this.pending = new Map(); // id -> {enqueue, close, fail, headResolve, timer, headersSent}
        this.preOpenQueues = new Map(); // client ws id -> frames queued until agent sends wopened
        this.counter = 0;
        // APNs signer (see ../../apns.mjs); null when the deployment has no
        // APNS_KEY secret — the agent is then told `unsupported` and the
        // desktop stops trying. The provider token is cached on the instance.
        this.apns = undefined;
    }

    apnsSigner() {
        if (this.apns === undefined) {
            try {
                this.apns = apnsSignerFromEnv(this.env);
            } catch (err) {
                console.error('[relay] APNs key misconfigured:', err instanceof Error ? err.message : err);
                this.apns = null;
            }
        }
        return this.apns;
    }

    // Agent asked us to notify its phone(s). The desktop never sees the APNs
    // key; it only learns per-token outcomes so it can forget dead tokens.
    async handlePush(frame) {
        const id = String(frame.id || '');
        const signer = this.apnsSigner();
        if (!signer) {
            this.sendToAgent({ t: 'pushed', id, unsupported: true });
            return;
        }
        const results = await sendWithFetch(signer, apnsTopic(this.env), frame.notifications);
        const failed = results.filter(r => r.status !== 200).length;
        if (failed)
            console.warn(
                `[relay] push: ${failed}/${results.length} rejected`,
                results.filter(r => r.status !== 200).map(r => r.reason || r.status)
            );
        this.sendToAgent({ t: 'pushed', id, results });
    }

    nextId(prefix) {
        return `${prefix}${++this.counter}-${Math.floor(Math.random() * 1e6)}`;
    }

    agentSocket() {
        const sockets = this.ctx.getWebSockets('agent');
        for (const ws of sockets) {
            if (ws.deserializeAttachment()?.registered) return ws;
        }
        return null;
    }

    sendToAgent(frame) {
        const agent = this.agentSocket();
        if (!agent) return false;
        try {
            agent.send(JSON.stringify(frame));
            return true;
        } catch {
            return false;
        }
    }

    async fetch(request) {
        const role = request.headers.get('x-alma-tunnel-role');
        if (role === 'agent') return this.acceptAgent();
        if (role === 'client') {
            if ((request.headers.get('upgrade') || '').toLowerCase() === 'websocket') {
                return this.acceptClientSocket(request);
            }
            return this.tunnelHttp(request);
        }
        return json(400, { error: 'Bad tunnel request' });
    }

    acceptAgent() {
        const pair = new WebSocketPair();
        const [client, server] = Object.values(pair);
        this.ctx.acceptWebSocket(server, ['agent']);
        server.serializeAttachment({ role: 'agent', registered: false });
        return new Response(null, { status: 101, webSocket: client });
    }

    acceptClientSocket(request) {
        const agent = this.agentSocket();
        if (!agent) return json(502, { error: 'Desktop is offline or the connect code is invalid' });

        const url = new URL(request.url);
        const id = this.nextId('w');
        const pair = new WebSocketPair();
        const [client, server] = Object.values(pair);
        this.ctx.acceptWebSocket(server, ['client', `c:${id}`]);
        server.serializeAttachment({ role: 'client', id });
        this.preOpenQueues.set(id, []);
        this.sendToAgent({ t: 'wopen', id, path: url.pathname + url.search });
        return new Response(null, { status: 101, webSocket: client });
    }

    async tunnelHttp(request) {
        const agent = this.agentSocket();
        if (!agent) return json(502, { error: 'Desktop is offline or the connect code is invalid' });

        const url = new URL(request.url);
        const id = this.nextId('h');

        let body;
        try {
            const buf = await request.arrayBuffer();
            if (buf.byteLength > MAX_BODY) return json(413, { error: 'Request body too large' });
            body = buf.byteLength > 0 ? new Uint8Array(buf) : null;
        } catch {
            return json(400, { error: 'Failed to read request body' });
        }

        const headers = {};
        for (const [key, value] of request.headers) {
            const k = key.toLowerCase();
            if (k === 'host' || k === 'connection' || k === 'content-length' || k === 'accept-encoding' || k.startsWith('x-alma-tunnel') || k.startsWith('cf-'))
                continue;
            headers[k] = value;
        }

        const entry = {
            enqueue: null,
            close: null,
            fail: null,
            headResolve: null,
            headersSent: false,
            timer: null,
        };
        this.pending.set(id, entry);

        const head = new Promise(resolve => {
            entry.headResolve = resolve;
            entry.timer = setTimeout(() => {
                if (this.pending.get(id) === entry && !entry.headersSent) {
                    this.pending.delete(id);
                    this.sendToAgent({ t: 'hcancel', id });
                    resolve({ status: 504, error: true, message: 'Desktop did not respond in time' });
                }
            }, HEAD_TIMEOUT_MS);
        });

        const self = this;
        const stream = new ReadableStream({
            start(controller) {
                entry.enqueue = chunk => {
                    try {
                        controller.enqueue(chunk);
                    } catch {
                        /* client gone */
                    }
                };
                entry.close = () => {
                    try {
                        controller.close();
                    } catch {
                        /* already closed */
                    }
                };
                entry.fail = message => {
                    try {
                        controller.error(new Error(message));
                    } catch {
                        /* already closed */
                    }
                };
            },
            cancel() {
                if (self.pending.get(id) === entry) {
                    self.pending.delete(id);
                    clearTimeout(entry.timer);
                    self.sendToAgent({ t: 'hcancel', id });
                }
            },
        });

        const sent = this.sendToAgent({
            t: 'hreq',
            id,
            method: request.method,
            path: url.pathname + url.search,
            headers,
            b: body ? b64encode(body) : undefined,
        });
        if (!sent) {
            this.pending.delete(id);
            clearTimeout(entry.timer);
            return json(502, { error: 'Desktop disconnected from relay' });
        }

        const res = await head;
        if (res.error) {
            this.pending.delete(id);
            return json(res.status, { error: res.message });
        }
        entry.headersSent = true;

        const resHeaders = new Headers();
        for (const [key, value] of Object.entries(res.headers || {})) {
            const k = key.toLowerCase();
            if (k === 'connection' || k === 'keep-alive' || k === 'transfer-encoding' || k === 'content-length') continue;
            resHeaders.append(key, value);
        }

        if (res.status === 204 || res.status === 304) {
            this.pending.delete(id);
            clearTimeout(entry.timer);
            return new Response(null, { status: res.status, headers: resHeaders });
        }
        return new Response(stream, { status: res.status, headers: resHeaders });
    }

    async webSocketMessage(ws, message) {
        const attachment = ws.deserializeAttachment() || {};

        if (attachment.role === 'client') {
            // Phone -> desktop traffic on a bridged socket.
            const frame =
                typeof message === 'string'
                    ? { t: 'wmsg', id: attachment.id, s: message }
                    : { t: 'wmsg', id: attachment.id, b: b64encode(new Uint8Array(message)) };
            const queue = this.preOpenQueues.get(attachment.id);
            if (queue) queue.push(frame);
            else this.sendToAgent(frame);
            return;
        }

        if (attachment.role !== 'agent') return;

        let frame;
        try {
            frame = JSON.parse(typeof message === 'string' ? message : new TextDecoder().decode(message));
        } catch {
            return;
        }

        if (frame.t === 'register') {
            // Community-account gate: when RELAY_TOKEN_SECRET is set, the
            // register `key` must be a valid relay token minted by the
            // community API for a (non-banned) account. Falls back to a shared
            // RELAY_REGISTRATION_KEY when only that is configured, or open when
            // neither is set (self-hosted / personal).
            let account = null;
            if (this.env.RELAY_TOKEN_SECRET) {
                const claims = await verifyRelayToken(frame.key || '', this.env.RELAY_TOKEN_SECRET);
                if (!claims) {
                    ws.send(JSON.stringify({ t: 'error', message: 'Sign in with your Alma account to use this relay' }));
                    ws.close(4401, 'Relay token required');
                    return;
                }
                account = claims.sub;
            } else {
                const expectedKey = this.env.RELAY_REGISTRATION_KEY || '';
                if (expectedKey && frame.key !== expectedKey) {
                    ws.send(JSON.stringify({ t: 'error', message: 'Invalid registration key' }));
                    ws.close(4003, 'Invalid registration key');
                    return;
                }
            }
            // The DO is named by the token hash (with an "apac:" prefix on
            // the Asia-Pacific set), so a mismatched register frame means
            // the agent dialed the wrong device id.
            if (frame.tokenHash !== this.ctx.id.name?.replace(/^apac:/, '')) {
                ws.send(JSON.stringify({ t: 'error', message: 'Token hash mismatch' }));
                ws.close(4002, 'Token hash mismatch');
                return;
            }
            let replaced = false;
            for (const other of this.ctx.getWebSockets('agent')) {
                if (other !== ws) {
                    replaced = true;
                    // Unregister first: if the old socket is half-open (the
                    // desktop's heartbeat already gave up on it), its close
                    // event may arrive minutes later or never, and must not
                    // then tear down tunnels that belong to this new agent.
                    try {
                        other.serializeAttachment({ role: 'agent', registered: false, replaced: true });
                    } catch {
                        /* ignore */
                    }
                    try {
                        other.close(4000, 'Replaced by a newer connection');
                    } catch {
                        /* ignore */
                    }
                }
            }
            // Every bridged phone socket was paired with a responder on the
            // previous agent connection, which the desktop has torn down. Left
            // open, the phone keeps sending into a socket id the new agent has
            // never heard of: the edge still answers its pings, so it never
            // redials, and every request times out (Node edition: Agent.destroy).
            if (replaced) this.dropTunnels('Desktop reconnected');
            ws.serializeAttachment({ role: 'agent', registered: true, account });
            ws.send(JSON.stringify({ t: 'registered' }));
            if (account) console.log(`[relay] agent registered for account ${account}`);
            return;
        }

        if (!attachment.registered) return;

        switch (frame.t) {
            case 'push':
                await this.handlePush(frame);
                return;
            case 'hres': {
                const entry = this.pending.get(frame.id);
                if (!entry) {
                    this.sendToAgent({ t: 'hcancel', id: frame.id });
                    return;
                }
                clearTimeout(entry.timer);
                entry.headResolve?.({ status: frame.status || 200, headers: frame.headers || {} });
                break;
            }
            case 'hchunk': {
                const entry = this.pending.get(frame.id);
                if (!entry) return;
                entry.enqueue?.(b64decode(frame.b || ''));
                break;
            }
            case 'hend': {
                const entry = this.pending.get(frame.id);
                if (!entry) return;
                this.pending.delete(frame.id);
                entry.close?.();
                break;
            }
            case 'herr': {
                const entry = this.pending.get(frame.id);
                if (!entry) return;
                this.pending.delete(frame.id);
                clearTimeout(entry.timer);
                if (!entry.headersSent) {
                    entry.headResolve?.({ status: 502, error: true, message: String(frame.message || 'Upstream error') });
                } else {
                    entry.fail?.(String(frame.message || 'Upstream error'));
                }
                break;
            }
            case 'wopened': {
                const queue = this.preOpenQueues.get(String(frame.id));
                this.preOpenQueues.delete(String(frame.id));
                for (const queued of queue || []) this.sendToAgent(queued);
                break;
            }
            case 'werr': {
                this.preOpenQueues.delete(String(frame.id));
                this.closeClientSocket(String(frame.id), 1011, 'Desktop could not open the socket');
                break;
            }
            case 'wmsg': {
                const client = this.clientSocket(String(frame.id));
                if (!client) return;
                try {
                    if (typeof frame.s === 'string') client.send(frame.s);
                    else if (typeof frame.b === 'string') client.send(b64decode(frame.b));
                } catch {
                    /* client gone */
                }
                break;
            }
            case 'wclose': {
                this.preOpenQueues.delete(String(frame.id));
                this.closeClientSocket(String(frame.id), sanitizeCloseCode(frame.code), String(frame.reason || ''));
                break;
            }
        }
    }

    clientSocket(id) {
        return this.ctx.getWebSockets(`c:${id}`)[0] || null;
    }

    closeClientSocket(id, code, reason) {
        const client = this.clientSocket(id);
        if (!client) return;
        try {
            client.close(code, reason);
        } catch {
            /* ignore */
        }
    }

    async webSocketClose(ws, code, reason) {
        // Finish the close handshake: the runtime does not answer the peer's
        // close frame for us, and until we close our end the peer sits in
        // CLOSING until the edge drops the TCP connection (~10 s, code 1006).
        try {
            ws.close(sanitizeCloseCode(code), String(reason || '').slice(0, 120));
        } catch {
            /* already closed */
        }
        const attachment = ws.deserializeAttachment() || {};
        if (attachment.role === 'agent' && attachment.registered) {
            // Desktop went away: fail in-flight requests, drop bridged sockets.
            this.dropTunnels('Desktop disconnected');
        } else if (attachment.role === 'client') {
            this.preOpenQueues.delete(attachment.id);
            this.sendToAgent({ t: 'wclose', id: attachment.id, code: 1000 });
        }
    }

    /** Fail in-flight requests and close every bridged phone socket. */
    dropTunnels(reason) {
        for (const [id, entry] of this.pending) {
            clearTimeout(entry.timer);
            if (!entry.headersSent) entry.headResolve?.({ status: 502, error: true, message: 'Desktop disconnected from relay' });
            else entry.fail?.('Desktop disconnected from relay');
            this.pending.delete(id);
        }
        this.preOpenQueues.clear();
        for (const client of this.ctx.getWebSockets('client')) {
            try {
                client.close(1012, reason);
            } catch {
                /* ignore */
            }
        }
    }

    async webSocketError(ws) {
        return this.webSocketClose(ws, 1011, 'WebSocket error');
    }
}

function sanitizeCloseCode(code) {
    const n = Number(code);
    if (n === 1000 || (n >= 3000 && n <= 4999)) return n;
    return 1000;
}
