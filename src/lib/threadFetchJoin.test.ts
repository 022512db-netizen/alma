import { describe, expect, it, vi } from 'vitest';
import { createJoinableThreadFetch } from './threadFetchJoin';

function deferred<T>() {
    let resolve!: (v: T) => void;
    let reject!: (e: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

describe('createJoinableThreadFetch', () => {
    it('joins a fetch in flight requested at or after the fence', async () => {
        let clock = 100;
        const pending = deferred<string>();
        const fetchOnce = vi.fn(() => pending.promise);
        const fetchThread = createJoinableThreadFetch(() => ++clock, fetchOnce);
        const fence = clock; // fence taken before the first fetch starts
        const first = fetchThread('a');
        const second = fetchThread('a', fence);
        expect(fetchOnce).toHaveBeenCalledTimes(1);
        expect(second).toBe(first);
        pending.resolve('thread-a');
        await expect(second).resolves.toBe('thread-a');
    });

    it('never joins a fetch requested before the fence', () => {
        let clock = 100;
        const fetchOnce = vi.fn(() => new Promise<string>(() => {}));
        const fetchThread = createJoinableThreadFetch(() => ++clock, fetchOnce);
        fetchThread('a');
        const fence = ++clock; // re-entry after the first fetch started
        fetchThread('a', fence);
        expect(fetchOnce).toHaveBeenCalledTimes(2);
        expect((fetchOnce.mock.calls[1] as unknown[])[1]).toBeGreaterThan(fence);
    });

    it('fetches anew without a fence, for another thread, and after settling', async () => {
        let clock = 0;
        const fetchOnce = vi.fn(async (id: string) => id);
        const fetchThread = createJoinableThreadFetch(() => ++clock, fetchOnce);
        const p1 = fetchThread('a');
        fetchThread('a');
        fetchThread('b', 0);
        expect(fetchOnce).toHaveBeenCalledTimes(3);
        await p1;
        await Promise.resolve();
        const p4 = fetchThread('a', 0);
        expect(fetchOnce).toHaveBeenCalledTimes(4);
        expect(fetchThread('a', 0)).toBe(p4);
        expect(fetchOnce).toHaveBeenCalledTimes(4);
    });

    it('a failed fetch is shared by its joiners and then forgotten', async () => {
        let clock = 0;
        const pending = deferred<string>();
        const fetchOnce = vi.fn().mockReturnValueOnce(pending.promise).mockResolvedValue('ok');
        const fetchThread = createJoinableThreadFetch(() => ++clock, fetchOnce);
        const first = fetchThread('a');
        const joined = fetchThread('a', 0);
        pending.reject(new Error('down'));
        await expect(first).rejects.toThrow('down');
        await expect(joined).rejects.toThrow('down');
        await expect(fetchThread('a', 0)).resolves.toBe('ok');
    });
});
