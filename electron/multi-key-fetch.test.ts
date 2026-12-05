import { beforeEach, describe, expect, it } from 'vitest';
import { clearKeyHits, hasMultipleApiKeys, keyDoesNotFit, mergeModelLists, primaryApiKey, splitApiKeys, withMultiKeyRotation } from './multi-key-fetch';

type Call = { url: string; auth: string | null; goog: string | null };

function gateway(answer: (key: string, url: URL, body: string | undefined) => Response) {
    const calls: Call[] = [];
    const f = (async (input: RequestInfo | URL, init: RequestInit = {}) => {
        const h = new Headers(init.headers);
        const url = new URL(String(input));
        calls.push({ url: url.toString(), auth: h.get('authorization'), goog: h.get('x-goog-api-key') });
        const key = (h.get('authorization') ?? '').replace(/^Bearer /, '') || h.get('x-goog-api-key') || h.get('x-api-key') || url.searchParams.get('key') || '';
        return answer(key, url, typeof init.body === 'string' ? init.body : undefined);
    }) as typeof fetch;
    return { calls, fetch: withMultiKeyRotation(f) };
}

const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { 'content-type': 'application/json' } });

describe('multi-key fetch (alma-releases#894)', () => {
    beforeEach(() => clearKeyHits());

    it('splits a key field', () => {
        expect(splitApiKeys(' sk-a, sk-b\nsk-c,,sk-a ')).toEqual(['sk-a', 'sk-b', 'sk-c']);
        expect(hasMultipleApiKeys('sk-a')).toBe(false);
        expect(hasMultipleApiKeys('sk-a,sk-b')).toBe(true);
        expect(primaryApiKey('sk-a,sk-b')).toBe('sk-a');
        expect(primaryApiKey('')).toBe('');
    });

    it('leaves a single key alone', async () => {
        const g = gateway(() => json({ ok: true }));
        await g.fetch('https://gw.example/v1/chat/completions', { method: 'POST', headers: { Authorization: 'Bearer sk-a' }, body: '{"model":"m"}' });
        expect(g.calls.map(c => c.auth)).toEqual(['Bearer sk-a']);
    });

    it('tries the next key when one does not cover the model, and remembers the hit', async () => {
        const g = gateway((key, _u, body) => {
            const model = JSON.parse(body ?? '{}').model;
            if (model === 'claude' && key === 'sk-claude') return json({ ok: key });
            if (model === 'gpt' && key === 'sk-gpt') return json({ ok: key });
            return json({ error: { message: '当前分组 default 下对于模型 x 无可用渠道' } }, 503);
        });
        const req = (model: string) =>
            g.fetch('https://gw.example/v1/chat/completions', { method: 'POST', headers: { Authorization: 'Bearer sk-gpt,sk-claude' }, body: JSON.stringify({ model }) });
        expect(await (await req('claude')).json()).toEqual({ ok: 'sk-claude' });
        expect(g.calls.map(c => c.auth)).toEqual(['Bearer sk-gpt', 'Bearer sk-claude']);
        g.calls.length = 0;
        await req('claude');
        expect(g.calls.map(c => c.auth)).toEqual(['Bearer sk-claude']);
        g.calls.length = 0;
        await req('gpt');
        expect(g.calls.map(c => c.auth)).toEqual(['Bearer sk-gpt']);
    });

    it('returns an error that is not about the key without trying the others', async () => {
        const g = gateway(() => json({ error: { message: 'messages: field required' } }, 400));
        const r = await g.fetch('https://gw.example/v1/chat/completions', { method: 'POST', headers: { Authorization: 'Bearer a,b' }, body: '{"model":"m"}' });
        expect(r.status).toBe(400);
        expect(g.calls).toHaveLength(1);
    });

    it('returns the last answer when no key fits', async () => {
        const g = gateway(key => json({ error: key }, 401));
        const r = await g.fetch('https://gw.example/v1/messages', { method: 'POST', headers: { 'x-api-key': 'a\nb\nc' }, body: '{}' });
        expect(r.status).toBe(401);
        expect(await r.json()).toEqual({ error: 'c' });
    });

    it('sends a body that cannot be replayed once', async () => {
        const g = gateway(() => json({}, 401));
        const body = new ReadableStream({ start: c => c.close() });
        await g.fetch('https://gw.example/v1/x', { method: 'POST', headers: { Authorization: 'Bearer a,b' }, body, duplex: 'half' } as RequestInit);
        expect(g.calls).toHaveLength(1);
    });

    it('merges every key’s model list', async () => {
        const g = gateway(key =>
            key === 'a' ? json({ object: 'list', data: [{ id: 'gpt-5' }, { id: 'shared' }] }) : key === 'b' ? json({ data: [{ id: 'claude' }, { id: 'shared' }] }) : json({}, 401)
        );
        const r = await g.fetch('https://gw.example/v1/models', { headers: { Authorization: 'Bearer a,b,c' } });
        expect(r.status).toBe(200);
        expect((await r.json()).data.map((m: { id: string }) => m.id)).toEqual(['gpt-5', 'shared', 'claude']);
    });

    it('rotates the Gemini header and query key together', async () => {
        const g = gateway((_k, url) => (url.searchParams.get('key') === 'g2' ? json({ ok: 1 }) : json({}, 403)));
        const r = await g.fetch('https://generativelanguage.googleapis.com/v1beta/models/x:generateContent?key=g1,g2', {
            method: 'POST',
            headers: { 'x-goog-api-key': 'g1,g2' },
            body: '{}',
        });
        expect(r.ok).toBe(true);
        expect(g.calls.map(c => [c.goog, new URL(c.url).searchParams.get('key')])).toEqual([
            ['g1', 'g1'],
            ['g2', 'g2'],
        ]);
    });

    it('merges Gemini model lists', () => {
        expect(mergeModelLists([{ models: [{ name: 'a' }], nextPageToken: 't' }, { models: [{ name: 'b' }, { name: 'a' }] }])).toEqual({ models: [{ name: 'a' }, { name: 'b' }] });
    });

    it('reads key problems from the body', async () => {
        expect(await keyDoesNotFit(json({ error: 'No available channel for model x' }, 503))).toBe(true);
        expect(await keyDoesNotFit(json({ error: 'upstream timeout' }, 502))).toBe(false);
        expect(await keyDoesNotFit(json({}, 429))).toBe(true);
    });
});
