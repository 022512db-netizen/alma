import { EventEmitter } from 'events';
import http from 'http';
import type { AddressInfo } from 'net';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { GoShardingStrategy, goMakeRequest, handleGoDiscordRT, resetGoDiscordForTest, useGoDiscord, wireDiscordClient } from './discord-wire';

type Seen = { method: string; url: string; headers: http.IncomingHttpHeaders; body: Buffer };

let server: http.Server;
let base: string;
let seen: Seen[];
let answer: (req: Seen, res: http.ServerResponse) => void;

function listen(): Promise<string> {
    seen = [];
    server = http.createServer((req, res) => {
        const chunks: Buffer[] = [];
        req.on('data', c => chunks.push(c));
        req.on('end', () => {
            const s = { method: req.method!, url: req.url!, headers: req.headers, body: Buffer.concat(chunks) };
            seen.push(s);
            answer(s, res);
        });
    });
    return new Promise(resolve => server.listen(0, '127.0.0.1', () => resolve(`http://127.0.0.1:${(server.address() as AddressInfo).port}`)));
}

beforeEach(async () => {
    resetGoDiscordForTest();
    base = await listen();
    useGoDiscord(base, 'sekret');
});

afterEach(async () => {
    resetGoDiscordForTest();
    server.closeAllConnections();
    await new Promise(r => server.close(r));
});

const API = 'https://discord.com/api/v10';

describe('discord REST wire', () => {
    it('hands a request to Go with its headers, body, REST id and timeout', async () => {
        answer = (_req, res) => {
            res.writeHead(200, { 'x-alma-go-wire': 'ok', 'x-alma-go-status-text': 'OK', 'content-type': 'application/json', 'x-up': '1' });
            res.end('{"id":"5"}');
        };
        const fallback = vi.fn();
        const make = goMakeRequest('rest-1', 15000, fallback);
        const res = await make(`${API}/channels/1/messages`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Authorization: 'Bot tok', 'User-Agent': 'DiscordBot (https://discord.js.org, 2.6.0)' },
            body: '{"content":"hi"}',
        });
        expect(fallback).not.toHaveBeenCalled();
        expect(res.status).toBe(200);
        expect(res.ok).toBe(true);
        expect(res.statusText).toBe('OK');
        expect(res.headers.get('x-up')).toBe('1');
        expect(res.headers.get('x-alma-go-wire')).toBeNull();
        expect(await res.json()).toEqual({ id: '5' });
        const s = seen[0];
        expect(s.method).toBe('POST');
        expect(s.url).toBe('/__alma_go/discord-wire');
        expect(s.headers['x-alma-go-secret']).toBe('sekret');
        expect(decodeURIComponent(String(s.headers['x-alma-go-target']))).toBe(`${API}/channels/1/messages`);
        expect(JSON.parse(decodeURIComponent(String(s.headers['x-alma-go-headers'])))).toEqual([
            ['Content-Type', 'application/json'],
            ['Authorization', 'Bot tok'],
            ['User-Agent', 'DiscordBot (https://discord.js.org, 2.6.0)'],
        ]);
        expect(s.headers['x-alma-go-rest']).toBe('rest-1');
        expect(s.headers['x-alma-go-timeout']).toBe('15000');
        expect(s.body.toString()).toBe('{"content":"hi"}');
    });

    it('sends a FormData body as multipart with its boundary', async () => {
        answer = (_req, res) => {
            res.writeHead(204, { 'x-alma-go-wire': 'ok', 'x-alma-go-status-text': 'No%20Content' });
            res.end();
        };
        const fd = new FormData();
        fd.append('payload_json', '{"content":"file"}');
        fd.append('files[0]', new Blob([Buffer.from('abc')]), 'a.txt');
        const res = await goMakeRequest('r', 15000, vi.fn())(`${API}/channels/1/messages`, { method: 'POST', headers: {}, body: fd });
        expect(res.status).toBe(204);
        expect(res.statusText).toBe('No Content');
        const ct = String(seen[0].headers['content-type']);
        expect(ct).toMatch(/^multipart\/form-data; boundary=/);
        const body = seen[0].body.toString();
        expect(body).toContain('name="payload_json"');
        expect(body).toContain('filename="a.txt"');
    });

    it('throws the error Go hit after its retries, as undici would', async () => {
        answer = (_req, res) => {
            res.writeHead(200, { 'x-alma-go-wire': 'error', 'x-alma-go-error': 'This%20operation%20was%20aborted', 'x-alma-go-error-kind': 'abort', 'x-alma-go-error-code': 'ABORT_ERR' });
            res.end();
        };
        const make = goMakeRequest('r', 15000, vi.fn());
        const err = await make(`${API}/users/@me`, { method: 'GET', headers: {} }).catch(e => e);
        expect(err.name).toBe('AbortError');
        expect(err.message).toBe('This operation was aborted');
        answer = (_req, res) => {
            res.writeHead(200, { 'x-alma-go-wire': 'error', 'x-alma-go-error': 'connect%20ECONNREFUSED', 'x-alma-go-error-kind': 'net', 'x-alma-go-error-code': 'ECONNREFUSED' });
            res.end();
        };
        const err2 = await make(`${API}/users/@me`, { method: 'GET', headers: {} }).catch(e => e);
        expect(err2.code).toBe('ECONNREFUSED');
        expect(err2.name).toBe('Error');
    });

    it('sends it from here when Go defers, when Go is down, and for other URLs', async () => {
        answer = (_req, res) => {
            res.writeHead(200, { 'x-alma-go-wire': 'defer' });
            res.end();
        };
        const fallback = vi.fn(async () => new Response('x'));
        const make = goMakeRequest('r', 15000, fallback);
        await make(`${API}/users/@me`, { method: 'GET', headers: {} });
        expect(fallback).toHaveBeenCalledTimes(1);
        await make('https://cdn.discordapp.com/x.png', { method: 'GET' });
        expect(fallback).toHaveBeenCalledTimes(2);
        expect(seen).toHaveLength(1);
        server.closeAllConnections();
        await new Promise(r => server.close(r));
        await make(`${API}/users/@me`, { method: 'GET', headers: {} });
        expect(fallback).toHaveBeenCalledTimes(3);
        base = await listen(); // for afterEach
    });
});

// --- the gateway strategy ---

function fakeManager() {
    const sessions = new Map<number, unknown>();
    const m = new EventEmitter() as EventEmitter & { options: any; sessions: Map<number, unknown>; events: any[] };
    m.sessions = sessions;
    m.events = [];
    m.options = {
        retrieveSessionInfo: (id: number) => sessions.get(id) ?? null,
        updateSessionInfo: (id: number, info: unknown) => (info ? sessions.set(id, info) : sessions.delete(id)),
    };
    for (const e of ['hello', 'ready', 'resumed', 'dispatch', 'heartbeat', 'closed', 'error']) m.on(e, p => m.events.push([e, p]));
    return m;
}

class FakeSimple {
    static made: FakeSimple[] = [];
    spawned: number[] = [];
    connected = false;
    constructor(public manager: unknown) {
        FakeSimple.made.push(this);
    }
    async spawn(ids: number[]) {
        this.spawned = ids;
    }
    async connect() {
        this.connected = true;
    }
}

const djs = {
    Collection: Map,
    SimpleShardingStrategy: FakeSimple,
    managerToFetchingStrategyOptions: async () => ({
        token: 'tok',
        intents: 513,
        largeThreshold: 50,
        initialPresence: null,
        identifyProperties: { browser: '@discordjs/ws 1.2.3', device: '@discordjs/ws 1.2.3', os: 'darwin' },
        version: 10,
        encoding: 'json',
        handshakeTimeout: 30000,
        helloTimeout: 60000,
        readyTimeout: 15000,
        shardCount: 1,
        gatewayInformation: { url: 'wss://gateway.discord.gg', session_start_limit: { max_concurrency: 1 } },
    }),
};

function goAnswers(byOp: Record<string, unknown>) {
    answer = (req, res) => {
        const op = JSON.parse(req.body.toString()).op;
        const out = byOp[op] ?? { ok: true };
        if (typeof out === 'function') return (out as (res: http.ServerResponse) => void)(res);
        res.writeHead(200, { 'content-type': 'application/json' });
        res.end(JSON.stringify(out));
    };
}

describe('GoShardingStrategy', () => {
    it('starts the shards in Go and re-emits their events with the shard id', async () => {
        goAnswers({});
        const m = fakeManager();
        m.sessions.set(0, { sequence: 3, sessionId: 's', shardId: 0, shardCount: 1 });
        const st = new GoShardingStrategy(m, djs);
        await st.spawn([0]);
        const connected = st.connect();
        await vi.waitFor(() => expect(seen).toHaveLength(1));
        const start = JSON.parse(seen[0].body.toString());
        expect(start).toMatchObject({
            op: 'start',
            id: st.id,
            token: 'tok',
            intents: 513,
            largeThreshold: 50,
            url: 'wss://gateway.discord.gg',
            shardIds: [0],
            shardCount: 1,
            maxConcurrency: 1,
            sessions: { 0: { sequence: 3, sessionId: 's' } },
        });
        expect(seen[0].headers['x-alma-go-secret']).toBe('sekret');
        const rt = (events: unknown[]) => handleGoDiscordRT({ op: 'events', id: st.id, events });
        expect(rt([{ shardId: 0, t: 'hello' }]).status).toBe(200);
        rt([
            { shardId: 0, t: 'session', info: { sequence: 1, sessionId: 'new', shardId: 0, shardCount: 1 } },
            { shardId: 0, t: 'ready', data: { session_id: 'new' } },
            { shardId: 0, t: 'dispatch', data: { op: 0, t: 'READY', s: 1, d: {} } },
            { shardId: 0, t: 'heartbeat', ackAt: 10, heartbeatAt: 5, latency: 5 },
        ]);
        await connected;
        expect(m.sessions.get(0)).toMatchObject({ sessionId: 'new' });
        expect(m.events).toEqual([
            ['hello', { shardId: 0 }],
            ['ready', { data: { session_id: 'new' }, shardId: 0 }],
            ['dispatch', { data: { op: 0, t: 'READY', s: 1, d: {} }, shardId: 0 }],
            ['heartbeat', { ackAt: 10, heartbeatAt: 5, latency: 5, shardId: 0 }],
        ]);
        rt([{ shardId: 0, t: 'session', info: null }]);
        expect(m.sessions.has(0)).toBe(false);

        goAnswers({ status: { status: { 0: 3 } } });
        expect([...(await st.fetchStatus())]).toEqual([[0, 3]]);
        await st.send(0, { op: 3, d: { status: 'online' } });
        expect(JSON.parse(seen.at(-1)!.body.toString())).toEqual({ op: 'send', id: st.id, shardId: 0, payload: { op: 3, d: { status: 'online' } } });

        await st.destroy({ code: 1000, reason: 'bye' });
        expect(JSON.parse(seen.at(-1)!.body.toString())).toEqual({ op: 'destroy', id: st.id, code: 1000, reason: 'bye' });
        expect(handleGoDiscordRT({ op: 'events', id: st.id, events: [] }).status).toBe(410);
    });

    it('rejects connect with the shard error (an unrecoverable close)', async () => {
        goAnswers({});
        const m = fakeManager();
        const st = new GoShardingStrategy(m, djs);
        await st.spawn([0]);
        const connected = st.connect();
        await vi.waitFor(() => expect(seen).toHaveLength(1));
        handleGoDiscordRT({
            op: 'events',
            id: st.id,
            events: [
                { shardId: 0, t: 'closed', code: 4004 },
                { shardId: 0, t: 'error', message: 'Authentication failed' },
            ],
        });
        await expect(connected).rejects.toThrow('Authentication failed');
        expect(m.events[0]).toEqual(['closed', { code: 4004, shardId: 0 }]);
        expect(m.events[1][1].error.message).toBe('Authentication failed');
    });

    it('hands over to SimpleShardingStrategy when Go defers', async () => {
        goAnswers({ start: { defer: true } });
        FakeSimple.made = [];
        const st = new GoShardingStrategy(fakeManager(), djs);
        await st.spawn([0]);
        await st.connect();
        expect(FakeSimple.made).toHaveLength(1);
        expect(FakeSimple.made[0].spawned).toEqual([0]);
        expect(FakeSimple.made[0].connected).toBe(true);
        expect(handleGoDiscordRT({ op: 'events', id: st.id, events: [] }).status).toBe(410);
    });

    it('turns a missing shard into the RangeError SimpleShardingStrategy throws', async () => {
        goAnswers({
            send: (res: http.ServerResponse) => {
                res.writeHead(400, { 'content-type': 'application/json' });
                res.end('{"error":"Shard 4 not found"}');
            },
        });
        const st = new GoShardingStrategy(fakeManager(), djs);
        await expect(st.send(4, { op: 3 })).rejects.toBeInstanceOf(RangeError);
    });
});

describe('wireDiscordClient', () => {
    it('points the REST options and the gateway strategy at Go', () => {
        const client = { rest: { options: { timeout: 15000, retries: 3, globalRequestsPerSecond: 50 } as any }, options: { ws: { large_threshold: 50 } as any } };
        wireDiscordClient(client, { ...djs, DefaultRestOptions: { makeRequest: vi.fn() } });
        expect(client.rest.options.retries).toBe(0);
        expect(client.rest.options.timeout).toBe(2 ** 31 - 1);
        expect(client.rest.options.globalRequestsPerSecond).toBe(Infinity);
        expect(typeof client.rest.options.makeRequest).toBe('function');
        expect(client.options.ws.large_threshold).toBe(50);
        expect(client.options.ws.buildStrategy({})).toBeInstanceOf(GoShardingStrategy);
    });

    it('leaves the client alone without the gate', () => {
        resetGoDiscordForTest();
        const prev = process.env.ALMA_TEST_AUTH_BASE;
        delete process.env.ALMA_TEST_AUTH_BASE;
        const client = { rest: { options: { timeout: 15000, retries: 3 } as any }, options: { ws: {} as any } };
        wireDiscordClient(client, djs);
        expect(client.rest.options).toEqual({ timeout: 15000, retries: 3 });
        expect(client.options.ws.buildStrategy).toBeUndefined();
        if (prev !== undefined) process.env.ALMA_TEST_AUTH_BASE = prev;
    });
});
