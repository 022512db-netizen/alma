import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { clearGoPluginFetch, hasGoPluginFetch, pluginFetchBody, registerPluginFetchGoBridge, setGoPluginFetch } from './go-plugin-fetch-bridge';

// B103: the plugin's own fetch, run for a Go turn's model. No real network:
// every fetch here is a fake the test registers.
describe('plugin fetch for Go turns (B103)', () => {
    let base = '';
    let server: import('node:http').Server;

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerPluginFetchGoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret');
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const meta = (m: Record<string, unknown>) => Buffer.from(JSON.stringify(m), 'utf8').toString('base64');
    const post = (m: Record<string, unknown>, body?: string, secret = 's3cret') =>
        fetch(`${base}/__alma_go/plugin-fetch`, {
            method: 'POST',
            headers: { 'content-type': 'application/octet-stream', 'x-alma-go-secret': secret, 'x-alma-fetch': meta(m) },
            body,
        });
    const decodeHeaders = (res: Response) => JSON.parse(Buffer.from(res.headers.get('x-alma-headers') ?? '', 'base64').toString('utf8')) as [string, string][];

    it('refuses a caller without the secret, bad metadata and an unknown thread', async () => {
        expect((await post({ threadId: 't', url: 'https://x.example' }, undefined, 'nope')).status).toBe(403);
        expect((await post({ url: 'https://x.example' })).status).toBe(400);
        const res = await post({ threadId: 'unknown', url: 'https://x.example' });
        expect(res.status).toBe(404);
        expect((await res.json()).error).toContain('no plugin fetch');
    });

    it("runs the thread's fetch with the request and streams its answer back", async () => {
        const seen: { url: string; method?: string; headers: Record<string, string>; body: string | null }[] = [];
        setGoPluginFetch('t1', (async (input: RequestInfo | URL, init?: RequestInit) => {
            seen.push({
                url: String(input),
                method: init?.method,
                headers: init?.headers as Record<string, string>,
                body: typeof init?.body === 'string' ? init.body : null,
            });
            const stream = new ReadableStream<Uint8Array>({
                start(c) {
                    c.enqueue(new TextEncoder().encode('data: {"a":1}\n\n'));
                    c.enqueue(new TextEncoder().encode('data: [DONE]\n\n'));
                    c.close();
                },
            });
            return new Response(stream, { status: 201, statusText: 'Created', headers: { 'content-type': 'text/event-stream', 'x-plugin': 'é' } });
        }) as typeof fetch);
        const res = await post(
            { threadId: 't1', url: 'https://api.example/v1/responses', method: 'POST', headers: { Authorization: 'Bearer k', 'Content-Type': 'application/json' }, body: true },
            '{"model":"m"}',
        );
        expect(res.status).toBe(200);
        expect(res.headers.get('x-alma-status')).toBe('201');
        expect(res.headers.get('x-alma-status-text')).toBe('Created');
        expect(decodeHeaders(res)).toEqual(expect.arrayContaining([['content-type', 'text/event-stream'], ['x-plugin', 'é']]));
        expect(await res.text()).toBe('data: {"a":1}\n\ndata: [DONE]\n\n');
        // A JSON body reaches the plugin as a string, as the AI SDK passes it
        // under Node: plugins rewrite it only when typeof body === 'string'.
        expect(seen).toEqual([
            { url: 'https://api.example/v1/responses', method: 'POST', headers: { Authorization: 'Bearer k', 'Content-Type': 'application/json' }, body: '{"model":"m"}' },
        ]);
    });

    it('hands text bodies over as strings and binary ones as bytes', () => {
        const json = Buffer.from('{"model":"openai-codex:gpt-6.2-sol-high","input":"é"}', 'utf8');
        expect(pluginFetchBody(json, { 'Content-Type': 'application/json' })).toBe('{"model":"openai-codex:gpt-6.2-sol-high","input":"é"}');
        expect(pluginFetchBody(json, { 'content-type': 'application/vnd.api+json; charset=utf-8' })).toBe(json.toString('utf8'));
        expect(pluginFetchBody(json, {})).toBe(json.toString('utf8'));
        expect(pluginFetchBody(Buffer.from('a=1&b=2'), { 'Content-Type': 'application/x-www-form-urlencoded' })).toBe('a=1&b=2');
        const multipart = Buffer.from('--x\r\nContent-Type: text/plain\r\n\r\nhi\r\n--x--');
        expect(pluginFetchBody(multipart, { 'Content-Type': 'multipart/form-data; boundary=x' })).toBeInstanceOf(Uint8Array);
        const png = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0xff, 0xfe]);
        const bytes = pluginFetchBody(png, {});
        expect(bytes).toBeInstanceOf(Uint8Array);
        expect(Buffer.from(bytes as Uint8Array).equals(png)).toBe(true);
    });

    it('sends no body on a GET, and answers 502 when the fetch throws', async () => {
        let body: unknown = 'unset';
        setGoPluginFetch('t2', (async (_input: RequestInfo | URL, init?: RequestInit) => {
            body = init?.body;
            if (init?.method === 'GET') return new Response(null, { status: 204 });
            throw new Error('token refresh failed');
        }) as typeof fetch);
        const ok = await post({ threadId: 't2', url: 'https://api.example/models', method: 'GET', body: true });
        expect(ok.headers.get('x-alma-status')).toBe('204');
        expect(body).toBeUndefined();
        const bad = await post({ threadId: 't2', url: 'https://api.example/v1/responses', method: 'POST', body: true }, '{}');
        expect(bad.status).toBe(502);
        expect(await bad.json()).toEqual({ error: 'token refresh failed' });
    });

    it('releases a thread', () => {
        setGoPluginFetch('t3', (async () => new Response('')) as typeof fetch);
        expect(hasGoPluginFetch('t3')).toBe(true);
        clearGoPluginFetch('t3');
        expect(hasGoPluginFetch('t3')).toBe(false);
        setGoPluginFetch('t3', (async () => new Response('')) as typeof fetch);
        setGoPluginFetch('t3', undefined);
        expect(hasGoPluginFetch('t3')).toBe(false);
    });
});
