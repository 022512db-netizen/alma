import { afterEach, describe, expect, it, vi } from 'vitest';

import { FetchDeadlineError, fetchJsonWithDeadline } from './fetch-json-deadline';

describe('fetchJsonWithDeadline', () => {
    afterEach(() => vi.useRealTimers());

    it('returns parsed JSON when the response completes in time', async () => {
        const fetchImpl = vi.fn(async () => new Response('{"ok":true}', { status: 200 }));
        await expect(fetchJsonWithDeadline(fetchImpl, 'https://example.test/a.json', {}, 1_000)).resolves.toEqual({ ok: true });
        expect(fetchImpl).toHaveBeenCalledWith('https://example.test/a.json', expect.objectContaining({ signal: expect.any(AbortSignal) }));
    });

    it('rejects non-2xx responses', async () => {
        const fetchImpl = vi.fn(async () => new Response('nope', { status: 503 }));
        await expect(fetchJsonWithDeadline(fetchImpl, 'https://example.test/a.json', {}, 1_000)).rejects.toThrow('HTTP 503');
    });

    it('bounds the body read: headers then a stalled body still rejects at the deadline', async () => {
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
        let signal: AbortSignal | undefined;
        const fetchImpl = vi.fn(async (_url: unknown, init?: RequestInit) => {
            signal = init?.signal ?? undefined;
            return new Response(new ReadableStream({ start: c => c.enqueue(new TextEncoder().encode('{"a":')) }), { status: 200 });
        });
        const pending = fetchJsonWithDeadline(fetchImpl as unknown as typeof fetch, 'https://example.test/a.json', {}, 5_000, 'test');
        const assertion = expect(pending).rejects.toBeInstanceOf(FetchDeadlineError);
        await vi.advanceTimersByTimeAsync(5_001);
        await assertion;
        expect(signal?.aborted).toBe(true);
    });

    it('bounds the header wait too', async () => {
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
        const fetchImpl = vi.fn(() => new Promise<Response>(() => undefined));
        const pending = fetchJsonWithDeadline(fetchImpl, 'https://example.test/a.json', {}, 2_000);
        const assertion = expect(pending).rejects.toThrow(/no complete response within 2s/);
        await vi.advanceTimersByTimeAsync(2_001);
        await assertion;
    });
});
