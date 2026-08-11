/**
 * The contract that keeps the main process off V8's heap ceiling: however fast
 * the producer runs, only the newest snapshot is held. The SDK enqueues a deep
 * clone of the entire message on every chunk with no backpressure, so anything
 * that lets those pile up is an OOM waiting for a long enough session.
 */

import { describe, expect, it } from 'vitest';
import { coalesceLatest } from './coalesceStream';

/** Produces `n` values as fast as the event loop allows. */
async function* fastProducer(n: number, onEmit?: (i: number) => void): AsyncGenerator<number> {
    for (let i = 0; i < n; i++) {
        onEmit?.(i);
        yield i;
    }
}

describe('coalesceLatest', () => {
    it('delivers every value when the consumer keeps up', async () => {
        const seen: number[] = [];
        for await (const v of coalesceLatest(fastProducer(5))) seen.push(v);
        expect(seen).toEqual([0, 1, 2, 3, 4]);
    });

    it('drops superseded snapshots when the consumer lags, and always ends on the newest', async () => {
        const seen: number[] = [];
        for await (const v of coalesceLatest(fastProducer(200))) {
            seen.push(v);
            await new Promise(r => setTimeout(r, 1)); // a consumer that cannot keep up
        }

        // The point of the exercise: far fewer deliveries than emissions.
        expect(seen.length).toBeLessThan(200);
        // Never invents or reorders values, and the final state is the final value.
        expect(seen[seen.length - 1]).toBe(199);
        expect([...seen]).toEqual([...seen].sort((a, b) => a - b));
    });

    it('lets the producer run ahead instead of blocking it', async () => {
        // If the consumer's pace throttled the producer, this would emit ~3
        // values in the time three 5ms consumer steps take.
        let emitted = 0;
        const it = coalesceLatest(fastProducer(500, () => emitted++))[Symbol.asyncIterator]();
        await it.next();
        await new Promise(r => setTimeout(r, 20));
        expect(emitted).toBeGreaterThan(100);
        await it.return?.(undefined as never);
    });

    it('delivers what arrived before a failure, then throws it', async () => {
        async function* failing(): AsyncGenerator<number> {
            yield 1;
            throw new Error('upstream exploded');
        }
        const seen: number[] = [];
        await expect(async () => {
            for await (const v of coalesceLatest(failing())) {
                seen.push(v);
                await new Promise(r => setTimeout(r, 1));
            }
        }).rejects.toThrow('upstream exploded');
        expect(seen).toEqual([1]);
    });

    it('completes on an empty stream', async () => {
        const seen: number[] = [];
        // eslint-disable-next-line @typescript-eslint/no-empty-function
        async function* empty(): AsyncGenerator<number> {}
        for await (const v of coalesceLatest(empty())) seen.push(v);
        expect(seen).toEqual([]);
    });

    it('stops cleanly when the consumer breaks early', async () => {
        const seen: number[] = [];
        for await (const v of coalesceLatest(fastProducer(1000))) {
            seen.push(v);
            if (seen.length === 2) break;
        }
        expect(seen.length).toBe(2);
    });
});
