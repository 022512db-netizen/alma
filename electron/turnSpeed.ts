/** Output that came in a shorter burst is timed over the whole response. */
const MIN_DECODE_WINDOW_MS = 250;

/**
 * A model call's time spent writing its output: the response time less the
 * wait for the first output (prefill, queue), or the whole response time when
 * there is no first-output time or the output came in one burst (Discord:
 * xinmm). Mirrors server-go/ai/peak_speed.go DecodeWindowMs.
 */
export function decodeWindowMs(responseTimeMs: number, timeToFirstOutputMs: unknown): number {
    if (typeof timeToFirstOutputMs === 'number' && Number.isFinite(timeToFirstOutputMs)) {
        const d = responseTimeMs - timeToFirstOutputMs;
        if (d >= MIN_DECODE_WINDOW_MS) return d;
    }
    return responseTimeMs;
}

/**
 * How much of [first, last] tools were running: the union of their runs, so
 * parallel calls count once. All times on one clock. Mirrors
 * server-go/internal/turns/finalize.go toolBusyMs.
 */
export function toolBusyMs(runs: ReadonlyArray<{ start: number; durationMs: number }>, first: number, last: number): number {
    const spans = runs
        .filter((r) => Number.isFinite(r.start) && r.durationMs > 0)
        .map((r) => [Math.max(r.start, first), Math.min(r.start + r.durationMs, last)] as const)
        .filter(([a, b]) => b > a)
        .sort((x, y) => x[0] - y[0]);
    let busy = 0;
    let end = -Infinity;
    for (const [a, b] of spans) {
        if (a > end) {
            busy += b - a;
            end = b;
        } else if (b > end) {
            busy += b - end;
            end = b;
        }
    }
    return busy;
}

/**
 * The usage popup's "Tokens / second" for a turn: every step's output tokens
 * (thinking included) over the time the model spent writing those steps
 * (each step's decode window, see decodeWindowMs), so tool runs between
 * steps and the wait for each step's first token are not counted as output
 * time (Discord: xinmm).
 *
 * The turn's totalUsage is the LAST step's usage only, and it used to be
 * divided by the whole window from the first visible text to the end of the
 * turn, earlier steps and tool runs included: a tool-heavy turn on a thinking
 * model read 4 tok/s (Discord: G).
 *
 * Steps without timings (non-streaming providers, ACP) fall back to the
 * window from the first token to the end, less the time tools ran in it
 * (toolBusyMs). server-go/internal/turns/finalize.go mirrors this.
 */
export function turnTokensPerSecond(
    steps: readonly unknown[] | undefined,
    fallback: { outputTokens?: number | null; streamingDurationMs?: number | null; toolBusyMs?: number | null }
): number | undefined {
    let tokens = 0;
    let ms = 0;
    for (const step of steps ?? []) {
        const s = step as { usage?: { outputTokens?: unknown }; performance?: { responseTimeMs?: unknown; timeToFirstOutputMs?: unknown } } | null;
        const out = s?.usage?.outputTokens;
        const rt = s?.performance?.responseTimeMs;
        if (typeof out !== 'number' || !Number.isFinite(out) || out < 0) continue;
        if (typeof rt !== 'number' || !Number.isFinite(rt) || rt <= 0) continue;
        tokens += out;
        ms += decodeWindowMs(rt, s?.performance?.timeToFirstOutputMs);
    }
    if (tokens > 0 && ms > 0) return Number((tokens / (ms / 1000)).toFixed(2));
    const { outputTokens, streamingDurationMs, toolBusyMs: busy } = fallback;
    if (outputTokens == null || !streamingDurationMs || !(streamingDurationMs > 0)) return undefined;
    let window = streamingDurationMs;
    if (typeof busy === 'number' && busy > 0 && window - busy >= MIN_DECODE_WINDOW_MS) window -= busy;
    return Number((outputTokens / (window / 1000)).toFixed(2));
}

const PEAK_WINDOW_MS = 1000;

function isCJKTokenCodePoint(cp: number): boolean {
    return (
        (cp >= 0x3040 && cp <= 0x30ff) ||
        (cp >= 0x3400 && cp <= 0x4dbf) ||
        (cp >= 0x4e00 && cp <= 0x9fff) ||
        (cp >= 0xac00 && cp <= 0xd7af) ||
        (cp >= 0xf900 && cp <= 0xfaff) ||
        (cp >= 0x20000 && cp <= 0x2ffff)
    );
}

/** Lightweight delta token weight matching server-go/ai/peak_speed.go and iOS StreamSpeed.swift. */
export function estimateDeltaTokens(text: string): number {
    let n = 0;
    for (let i = 0; i < text.length; i++) {
        const cp = text.codePointAt(i)!;
        if (cp > 0xffff) i++;
        n += isCJKTokenCodePoint(cp) ? 1.0 : 0.25;
    }
    return n;
}

/**
 * Tracks a 1-second sliding-window output peak per model step and calibrates
 * it against the step's exact provider outputTokens on step completion.
 * Mirrors server-go/ai/peak_speed.go.
 */
export class StepPeakSpeedTracker {
    private readonly now: () => number;
    private samples: Array<{ ms: number; weight: number }> = [];
    private head = 0;
    private winWeight = 0;
    private maxWinWeight = 0;
    private totalWeight = 0;
    private firstMs: number | null = null;
    private lastMs = 0;
    private bestPeak = 0;

    constructor(now: () => number = () => performance.now()) {
        this.now = now;
    }

    observeChunk(chunk: unknown): void {
        if (!chunk || typeof chunk !== 'object') return;
        const p = chunk as Record<string, unknown>;
        const type = typeof p.type === 'string' ? p.type : '';
        let delta = '';
        if (type === 'text-delta' || type === 'reasoning-delta') {
            delta = typeof p.text === 'string' ? p.text : typeof p.delta === 'string' ? p.delta : '';
        } else if (type === 'tool-input-delta') {
            delta = typeof p.delta === 'string' ? p.delta : typeof p.text === 'string' ? p.text : '';
        } else {
            return;
        }
        if (delta) this.add(this.now(), delta);
    }

    add(ms: number, delta: string): void {
        const w = estimateDeltaTokens(delta);
        if (w <= 0) return;
        let t = Number.isFinite(ms) && ms >= 0 ? ms : 0;
        if (this.firstMs === null) {
            this.firstMs = t;
            this.lastMs = t;
        } else if (t < this.lastMs) {
            t = this.lastMs;
        } else {
            this.lastMs = t;
        }
        this.samples.push({ ms: t, weight: w });
        this.winWeight += w;
        this.totalWeight += w;
        while (this.head < this.samples.length && t - this.samples[this.head].ms >= PEAK_WINDOW_MS) {
            this.winWeight -= this.samples[this.head].weight;
            this.head++;
        }
        if (this.winWeight < 0) this.winWeight = 0;
        if (this.winWeight > this.maxWinWeight) this.maxWinWeight = this.winWeight;
        if (this.head > 256 && this.head * 2 >= this.samples.length) {
            this.samples = this.samples.slice(this.head);
            this.head = 0;
        }
    }

    finishStep(stepResult: unknown): number | undefined {
        const s = stepResult as {
            usage?: { outputTokens?: unknown };
            performance?: { responseTimeMs?: unknown; timeToFirstOutputMs?: unknown };
        } | null;
        const out = typeof s?.usage?.outputTokens === 'number' && Number.isFinite(s.usage.outputTokens) ? s.usage.outputTokens : 0;
        const rt =
            typeof s?.performance?.responseTimeMs === 'number' && Number.isFinite(s.performance.responseTimeMs)
                ? decodeWindowMs(s.performance.responseTimeMs, s.performance.timeToFirstOutputMs)
                : 0;
        let stepPeak: number | undefined;
        if (this.firstMs !== null && this.lastMs - this.firstMs >= PEAK_WINDOW_MS && this.totalWeight > 0 && this.maxWinWeight > 0 && out > 0) {
            let peak = (this.maxWinWeight / this.totalWeight) * out;
            if (rt > 0) {
                const avg = out / (rt / 1000);
                if (peak < avg) peak = avg;
            }
            if (Number.isFinite(peak) && peak > 0) {
                stepPeak = Number(peak.toFixed(2));
                if (stepPeak > this.bestPeak) this.bestPeak = stepPeak;
            }
        }
        this.resetStep();
        return stepPeak;
    }

    get peak(): number | undefined {
        return this.bestPeak > 0 ? this.bestPeak : undefined;
    }

    private resetStep(): void {
        this.samples = [];
        this.head = 0;
        this.winWeight = 0;
        this.maxWinWeight = 0;
        this.totalWeight = 0;
        this.firstMs = null;
        this.lastMs = 0;
    }
}

/**
 * Highest per-step calibrated 1s peak tok/s across the turn's steps (or fallback
 * measured by StepPeakSpeedTracker), clamped to at least avgTokensPerSecond so
 * peak never displays below average. Mirrors server-go/internal/turns/finalize.go.
 */
export function turnPeakTokensPerSecond(
    steps: readonly unknown[] | undefined,
    fallbackPeak?: number | null,
    avgTokensPerSecond?: number | null
): number | undefined {
    let best = 0;
    for (const step of steps ?? []) {
        const s = step as { performance?: { peakOutputTokensPerSecond?: unknown } } | null;
        const p = s?.performance?.peakOutputTokensPerSecond;
        if (typeof p === 'number' && Number.isFinite(p) && p > best) {
            best = p;
        }
    }
    if (typeof fallbackPeak === 'number' && Number.isFinite(fallbackPeak) && fallbackPeak > best) {
        best = fallbackPeak;
    }
    if (best <= 0) return undefined;
    if (typeof avgTokensPerSecond === 'number' && Number.isFinite(avgTokensPerSecond) && avgTokensPerSecond > best) {
        best = avgTokensPerSecond;
    }
    return Number(best.toFixed(2));
}
