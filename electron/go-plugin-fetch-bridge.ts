// go-bridge(turns) B103: a plugin provider's turn streams in Go
// (server-go/PLAN.md "B103"). Go builds the model from the plugin's SDK
// config; a plugin that supplies its own fetch (OAuth headers, request
// rewriting, a local auth proxy) keeps it, so the model's requests come back
// here: POST /__alma_go/plugin-fetch runs the fetch prepare registered for
// the thread (wrapFetchWithProxy(sdkConfig.fetch)) and streams the response.
//
// Request: the raw body (handed to the fetch as a string when it is text,
// as the AI SDK does under Node — see pluginFetchBody), and base64 JSON {threadId, url, method, headers,
// body: boolean} in X-Alma-Fetch. Answer: 200 with the upstream body, its
// status in X-Alma-Status / X-Alma-Status-Text and its headers as base64
// JSON [[name, value]] in X-Alma-Headers; 404 {error} when the thread has no
// plugin fetch; 502 {error} when the fetch threw.

import type express from 'express';
import { Readable } from 'node:stream';

type Fetch = typeof globalThis.fetch;

const fetches = new Map<string, Fetch>();

/** prepare's plugin fetch for a thread's Go turn (undefined: none). */
export function setGoPluginFetch(threadId: string, fetch: Fetch | undefined): void {
    if (fetch) fetches.set(threadId, fetch);
    else fetches.delete(threadId);
}

/** The turn ended: its plugin fetch is released. */
export function clearGoPluginFetch(threadId: string): void {
    fetches.delete(threadId);
}

export function hasGoPluginFetch(threadId: string): boolean {
    return fetches.has(threadId);
}

type FetchMeta = { threadId?: unknown; url?: unknown; method?: unknown; headers?: unknown; body?: unknown };

function readBody(req: express.Request): Promise<Buffer> {
    return new Promise((resolve, reject) => {
        const chunks: Buffer[] = [];
        req.on('data', (c: Buffer) => chunks.push(c));
        req.on('end', () => resolve(Buffer.concat(chunks)));
        req.on('error', reject);
    });
}

const TEXT_TYPE = /^(application\/([\w.+-]*\+)?json|application\/x-www-form-urlencoded|text\/)/i;

/**
 * The body as the plugin's fetch would get it under Node: the AI SDK hands
 * fetch a JSON string, and plugins rewrite it only when
 * `typeof init.body === 'string'` (openai-codex-auth maps
 * "gpt-x-high" to model + reasoning effort there). Text bodies — JSON, form,
 * text/*, or no content type — that are valid UTF-8 go back as a string;
 * anything else (multipart, audio, images) stays bytes.
 */
export function pluginFetchBody(raw: Buffer, headers: Record<string, string>): string | Uint8Array<ArrayBuffer> {
    const type = Object.entries(headers).find(([k]) => k.toLowerCase() === 'content-type')?.[1] ?? '';
    if (!type || TEXT_TYPE.test(type.trim())) {
        try {
            return new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(raw);
        } catch {
            // not UTF-8: hand it over as it came
        }
    }
    return new Uint8Array(raw);
}

export function registerPluginFetchGoBridge(app: express.Express, authorized: (req: express.Request) => boolean): void {
    app.post('/__alma_go/plugin-fetch', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        let meta: FetchMeta;
        try {
            meta = JSON.parse(Buffer.from(String(req.header('x-alma-fetch') ?? ''), 'base64').toString('utf8')) as FetchMeta;
        } catch {
            return res.status(400).json({ error: 'bad X-Alma-Fetch' });
        }
        const threadId = typeof meta.threadId === 'string' ? meta.threadId : '';
        const url = typeof meta.url === 'string' ? meta.url : '';
        if (!threadId || !url) return res.status(400).json({ error: 'threadId and url are required' });
        const fetch = fetches.get(threadId);
        if (!fetch) return res.status(404).json({ error: `no plugin fetch for thread ${threadId}` });
        const method = typeof meta.method === 'string' && meta.method ? meta.method : 'GET';
        const headers: Record<string, string> = {};
        if (meta.headers && typeof meta.headers === 'object') {
            for (const [k, v] of Object.entries(meta.headers as Record<string, unknown>)) {
                if (typeof v === 'string') headers[k] = v;
            }
        }
        const abort = new AbortController();
        res.on('close', () => {
            if (!res.writableFinished) abort.abort();
        });
        let upstream: Response;
        try {
            const raw = await readBody(req);
            const hasBody = meta.body === true && method !== 'GET' && method !== 'HEAD';
            upstream = await fetch(url, { method, headers, body: hasBody ? pluginFetchBody(raw, headers) : undefined, signal: abort.signal });
        } catch (error) {
            if (res.headersSent || res.destroyed) return;
            return res.status(502).json({ error: error instanceof Error ? error.message : String(error) });
        }
        const pairs: [string, string][] = [];
        upstream.headers.forEach((value, name) => pairs.push([name, value]));
        res.status(200);
        res.setHeader('X-Alma-Status', String(upstream.status));
        res.setHeader('X-Alma-Status-Text', (upstream.statusText || '').replace(/[^\x20-\x7e]/g, ''));
        res.setHeader('X-Alma-Headers', Buffer.from(JSON.stringify(pairs), 'utf8').toString('base64'));
        res.setHeader('Content-Type', 'application/octet-stream');
        if (!upstream.body) return res.end();
        const body = Readable.fromWeb(upstream.body as import('node:stream/web').ReadableStream<Uint8Array>);
        body.on('error', () => res.destroy());
        body.pipe(res);
    });
}
