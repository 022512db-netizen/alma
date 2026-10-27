import { describe, expect, it, vi } from 'vitest';
import { wrapFetchWithStreamUsageFallback } from './streamUsageOption';

const body = JSON.stringify({ model: 'm', stream: true, stream_options: { include_usage: true } });

describe('wrapFetchWithStreamUsageFallback', () => {
    it('passes successful responses straight through', async () => {
        const base = vi.fn(async () => new Response('ok'));
        const res = await wrapFetchWithStreamUsageFallback(base as unknown as typeof fetch)('u', { method: 'POST', body });
        expect(await res.text()).toBe('ok');
        expect(base).toHaveBeenCalledTimes(1);
    });

    it('retries once without stream_options when the endpoint rejects it', async () => {
        const base = vi
            .fn()
            .mockResolvedValueOnce(new Response('{"error":"Unrecognized request argument supplied: stream_options"}', { status: 400 }))
            .mockResolvedValueOnce(new Response('ok'));
        const res = await wrapFetchWithStreamUsageFallback(base as unknown as typeof fetch)('u', { method: 'POST', body });
        expect(await res.text()).toBe('ok');
        expect(base).toHaveBeenCalledTimes(2);
        expect(JSON.parse(base.mock.calls[1][1].body)).toEqual({ model: 'm', stream: true });
    });

    it('leaves unrelated errors alone', async () => {
        for (const [status, text] of [
            [400, '{"error":"context length exceeded"}'],
            [500, 'stream_options broke the server'],
        ] as const) {
            const base = vi.fn(async () => new Response(text, { status }));
            const res = await wrapFetchWithStreamUsageFallback(base as unknown as typeof fetch)('u', { method: 'POST', body });
            expect(res.status).toBe(status);
            expect(await res.text()).toBe(text);
            expect(base).toHaveBeenCalledTimes(1);
        }
    });
});
