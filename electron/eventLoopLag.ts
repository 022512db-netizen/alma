/**
 * How long this process's event loop has been blocked, recently.
 *
 * A 500 ms interval measures how late it fires; the lateness is time the loop
 * spent on something else (a long synchronous write, GC under memory
 * pressure). The stream watchdog asks this before it blames the provider:
 * when the loop itself was blocked, the provider's bytes were sitting unread
 * in the socket, and "the provider sent no data" was false (Discord: 顺子).
 */

const SAMPLE_MS = 500;
const KEEP_MS = 30 * 60_000;
/** Lateness under this is scheduling noise, not a block. */
const NOISE_MS = 50;

let samples: Array<{ at: number; lagMs: number }> = [];
let ticker: ReturnType<typeof setInterval> | null = null;
let last = 0;

export function startEventLoopLagMonitor(now: () => number = () => performance.now()): void {
    if (ticker) return;
    last = now();
    ticker = setInterval(() => {
        const t = now();
        recordEventLoopLag(Math.max(0, t - last - SAMPLE_MS));
        last = t;
    }, SAMPLE_MS);
    ticker.unref?.();
}

/** Exposed for tests: one sample's lateness, recorded at `at`. */
export function recordEventLoopLag(lagMs: number, at = Date.now()): void {
    if (lagMs < NOISE_MS) return;
    samples.push({ at, lagMs });
    const cutoff = at - KEEP_MS;
    if (samples.length > 0 && samples[0].at < cutoff) samples = samples.filter(s => s.at >= cutoff);
}

/** Milliseconds the loop was blocked since `sinceEpochMs` (Date.now() scale). */
export function eventLoopBlockedMsSince(sinceEpochMs: number): number {
    let total = 0;
    for (let i = samples.length - 1; i >= 0; i--) {
        const s = samples[i];
        if (s.at < sinceEpochMs) break;
        // A sample's lateness ends at s.at; only the part after `since` counts.
        total += Math.min(s.lagMs, s.at - sinceEpochMs);
    }
    return total;
}

export function resetEventLoopLagForTests(): void {
    samples = [];
    if (ticker) clearInterval(ticker);
    ticker = null;
}
