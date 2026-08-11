/**
 * Drain an async iterable eagerly and hand the consumer only the newest value.
 *
 * Why this exists, precisely: the AI SDK's `readUIMessageStream` builds its
 * output stream with `new ReadableStream({start})` — no queuing strategy — and
 * pumps it from `consumeStream`, which runs at the producer's pace regardless
 * of who is reading. Its `write()` does
 *
 *     controller.enqueue(structuredClone(state.message))
 *
 * on every chunk, without ever checking `desiredSize`. So there is no
 * backpressure, and each enqueued item is a deep copy of the WHOLE message —
 * every accumulated tool result included. A consumer that lags (and Alma's
 * does: it diffs parts, annotates tool timings, and writes SQLite once a
 * second, all on the main thread) leaves those copies piling up in a queue
 * that nothing bounds. With a fast model, or two threads at once, that queue
 * is what walks the main process into V8's heap ceiling — and crossing it is a
 * FATAL abort no handler can catch, which is what users experience as the app
 * vanishing mid-task.
 *
 * Coalescing is safe here because every consumer of these snapshots treats
 * them as STATE, not as events: deltas are computed by diffing against what
 * was last sent, so skipping an intermediate snapshot produces a larger delta,
 * never a wrong one. A tool that is running long enough to matter appears in
 * many consecutive snapshots, so its in-flight state is still observed.
 */
export function coalesceLatest<T>(source: AsyncIterable<T>): AsyncIterable<T> {
    return {
        async *[Symbol.asyncIterator]() {
            let latest: { value: T } | null = null;
            let done = false;
            let failure: unknown = null;
            let wake: (() => void) | null = null;

            const notify = () => {
                const w = wake;
                wake = null;
                w?.();
            };

            // Read as fast as the producer writes, so the SDK's queue never
            // holds more than the item in flight.
            const pump = (async () => {
                try {
                    for await (const value of source) {
                        latest = { value }; // older snapshots are superseded, and collectable
                        notify();
                    }
                } catch (err) {
                    failure = err ?? new Error('stream failed');
                } finally {
                    done = true;
                    notify();
                }
            })();

            try {
                for (;;) {
                    if (latest) {
                        const { value } = latest;
                        latest = null;
                        yield value;
                        continue;
                    }
                    // Surface the error only after the last good snapshot has
                    // been delivered — the caller still wants what arrived
                    // before the failure.
                    if (failure) throw failure;
                    if (done) return;
                    await new Promise<void>(resolve => {
                        wake = resolve;
                    });
                }
            } finally {
                // The consumer stopped early (break/return/throw). Let the pump
                // settle so its rejection is observed rather than surfacing as
                // an unhandled rejection.
                void pump.catch(() => {});
            }
        },
    };
}
