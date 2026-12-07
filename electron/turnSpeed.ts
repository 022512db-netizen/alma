/**
 * The usage popup's "Tokens / second" for a turn: every step's output tokens
 * (thinking included) over the time the model spent answering those steps
 * (each step's performance.responseTimeMs), so tool runs between steps are
 * not counted as model time.
 *
 * The turn's totalUsage is the LAST step's usage only, and it used to be
 * divided by the whole window from the first visible text to the end of the
 * turn, earlier steps and tool runs included: a tool-heavy turn on a thinking
 * model read 4 tok/s (Discord: G).
 *
 * Steps without timings (non-streaming providers, ACP) fall back to the old
 * reckoning. server-go/internal/turns/finalize.go mirrors this.
 */
export function turnTokensPerSecond(
    steps: readonly unknown[] | undefined,
    fallback: { outputTokens?: number | null; streamingDurationMs?: number | null }
): number | undefined {
    let tokens = 0;
    let ms = 0;
    for (const step of steps ?? []) {
        const s = step as { usage?: { outputTokens?: unknown }; performance?: { responseTimeMs?: unknown } } | null;
        const out = s?.usage?.outputTokens;
        const rt = s?.performance?.responseTimeMs;
        if (typeof out !== 'number' || !Number.isFinite(out) || out < 0) continue;
        if (typeof rt !== 'number' || !Number.isFinite(rt) || rt <= 0) continue;
        tokens += out;
        ms += rt;
    }
    if (tokens > 0 && ms > 0) return Number((tokens / (ms / 1000)).toFixed(2));
    const { outputTokens, streamingDurationMs } = fallback;
    return outputTokens != null && streamingDurationMs && streamingDurationMs > 0
        ? Number((outputTokens / (streamingDurationMs / 1000)).toFixed(2))
        : undefined;
}
