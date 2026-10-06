// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import useSWR, { SWRConfig } from 'swr';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { persistentRetry, swrConfig } from './swr-config';

beforeEach(() => {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    vi.useFakeTimers();
});
afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
});

it('keeps retrying a sidebar list past the default three attempts until the API answers', async () => {
    // The API server comes up late: the first six fetches fail.
    let calls = 0;
    const fetcher = async () => {
        calls += 1;
        if (calls <= 6) throw new Error('ECONNREFUSED');
        return ['thread-a', 'thread-b'];
    };
    let seen: string[] | undefined;
    function List() {
        const { data } = useSWR('threads-late-api', fetcher, persistentRetry);
        seen = data;
        return null;
    }
    const root = createRoot(document.createElement('div'));
    await act(async () => {
        root.render(
            <SWRConfig value={{ ...swrConfig, provider: () => new Map() }}>
                <List />
            </SWRConfig>
        );
    });
    for (let i = 0; i < 12 && !seen; i++) {
        await act(async () => {
            await vi.advanceTimersByTimeAsync(10_000);
        });
    }
    expect(calls).toBe(7);
    expect(seen).toEqual(['thread-a', 'thread-b']);
    await act(async () => root.unmount());
});
