import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiRequestTimeoutError, fetchWithTimeout } from './fetchWithTimeout';

describe('fetchWithTimeout', () => {
    afterEach(() => {
        vi.useRealTimers();
        vi.unstubAllGlobals();
    });

    it('aborts a local API request that never returns headers', async () => {
        vi.useFakeTimers();
        vi.stubGlobal(
            'fetch',
            vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
                return new Promise<Response>((_resolve, reject) => {
                    init?.signal?.addEventListener('abort', () => reject(init.signal?.reason), { once: true });
                });
            })
        );

        const pending = fetchWithTimeout('http://localhost/api/threads', {}, 2_000);
        const assertion = expect(pending).rejects.toBeInstanceOf(ApiRequestTimeoutError);
        await vi.advanceTimersByTimeAsync(2_000);

        await assertion;
    });

    it('preserves a caller abort instead of relabeling it as a timeout', async () => {
        const upstream = new AbortController();
        vi.stubGlobal(
            'fetch',
            vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
                return new Promise<Response>((_resolve, reject) => {
                    init?.signal?.addEventListener('abort', () => reject(init.signal?.reason), { once: true });
                });
            })
        );

        const pending = fetchWithTimeout('http://localhost/api/threads', { signal: upstream.signal }, 10_000);
        upstream.abort(new Error('caller cancelled'));

        await expect(pending).rejects.toThrow('caller cancelled');
    });
});
