import express from 'express';
import type { AddressInfo } from 'node:net';
import { afterEach, describe, expect, it } from 'vitest';
import { createIdempotencyMiddleware, IDEMPOTENCY_HEADER, IDEMPOTENT_REPLAY_HEADER } from './idempotent-requests';

const servers: { close: () => void }[] = [];
afterEach(() => servers.splice(0).forEach(s => s.close()));

function serve(app: express.Express): Promise<string> {
    return new Promise(resolve => {
        const server = app.listen(0, '127.0.0.1', () => {
            resolve(`http://127.0.0.1:${(server.address() as AddressInfo).port}`);
        });
        servers.push(server);
    });
}

function post(base: string, path: string, key?: string, signal?: AbortSignal) {
    return fetch(base + path, {
        method: 'POST',
        headers: { 'content-type': 'application/json', ...(key ? { [IDEMPOTENCY_HEADER]: key } : {}) },
        body: JSON.stringify({ method: 'agent.prompt', params: { text: 'hi' } }),
        signal,
    });
}

describe('idempotent requests', () => {
    // A prompt sent, the tunnel dropped before its answer, and sent again on
    // the next link: the agent gets it once and both calls get its answer.
    it('replays the first answer to a retry with the same key', async () => {
        const app = express();
        app.use(createIdempotencyMiddleware());
        app.use(express.json());
        let runs = 0;
        app.post('/api/herdr/rpc', (_req, res) => {
            runs += 1;
            res.json({ result: { run: runs } });
        });
        const base = await serve(app);
        const first = await post(base, '/api/herdr/rpc', 'k1');
        expect(await first.json()).toEqual({ result: { run: 1 } });
        expect(first.headers.get(IDEMPOTENT_REPLAY_HEADER)).toBeNull();
        const retry = await post(base, '/api/herdr/rpc', 'k1');
        expect(retry.status).toBe(200);
        expect(retry.headers.get(IDEMPOTENT_REPLAY_HEADER)).toBe('1');
        expect(retry.headers.get('content-type')).toContain('json');
        expect(await retry.json()).toEqual({ result: { run: 1 } });
        expect(runs).toBe(1);
        // Without a key, or with another one, it runs.
        await post(base, '/api/herdr/rpc');
        await post(base, '/api/herdr/rpc', 'k2');
        expect(runs).toBe(3);
    });

    // The caller of the first run goes away mid-call (its tunnel was cut);
    // the run finishes anyway and the retry, waiting, gets its answer.
    it('a retry waits for a first run whose caller went away', async () => {
        const app = express();
        app.use(createIdempotencyMiddleware());
        let runs = 0;
        let release!: () => void;
        const released = new Promise<void>(r => (release = r));
        let started!: () => void;
        const running = new Promise<void>(r => (started = r));
        app.post('/api/herdr/rpc', async (_req, res) => {
            runs += 1;
            started();
            await released;
            res.json({ result: 'done' });
        });
        const base = await serve(app);
        const abort = new AbortController();
        const first = post(base, '/api/herdr/rpc', 'k', abort.signal).catch(() => null);
        await running;
        abort.abort();
        await first;
        const retry = post(base, '/api/herdr/rpc', 'k');
        await new Promise(r => setTimeout(r, 30));
        release();
        const res = await retry;
        expect(await res.json()).toEqual({ result: 'done' });
        expect(res.headers.get(IDEMPOTENT_REPLAY_HEADER)).toBe('1');
        expect(runs).toBe(1);
    });

    it('keys expire', async () => {
        let t = 1_000;
        const app = express();
        app.use(createIdempotencyMiddleware({ ttlMs: 1_000, now: () => t }));
        let runs = 0;
        app.post('/p', (_req, res) => {
            runs += 1;
            res.json({ runs });
        });
        const base = await serve(app);
        await post(base, '/p', 'k');
        t += 2_000;
        await post(base, '/p', 'k');
        expect(runs).toBe(2);
    });
});
