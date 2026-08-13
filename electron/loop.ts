/**
 * Loops: re-run a prompt on a thread at an interval.
 *
 * Modelled on Claude Code's /loop, which fires a prompt on a cron schedule
 * while the session stays open. The pairing with Goal is the point: a loop
 * supplies the rhythm, a goal supplies the finish line, and together they let a
 * thread poll something until it is done.
 *
 * Three departures, all because Alma is a resident app rather than a terminal
 * session:
 *
 * 1. A loop belongs to a THREAD and is persisted, so it survives a restart.
 *    Claude Code's loops are session-scoped and come back only on --resume,
 *    which is the right call for a CLI and the wrong one here: Alma is already
 *    running in the background, and "watch this until it happens" is most of
 *    why someone would want it.
 *
 * 2. Because it survives, it must expire. A forgotten loop in a terminal dies
 *    with the terminal; a forgotten loop here would still be spending money
 *    next week. Seven days, the same bound Claude Code uses, plus an iteration
 *    ceiling.
 *
 * 3. No dynamic self-pacing. That mode has the model choose the next delay,
 *    which needs a tool the model can call, and Alma is deliberately
 *    skill-first — no new built-in tools. Fixed intervals cover polling, which
 *    is what loops are for.
 *
 * Everything here is pure: what to fire and when. Firing belongs to the server.
 */

export type LoopState = {
    /** The prompt re-sent each iteration. */
    prompt: string;
    /** Milliseconds between iterations. */
    intervalMs: number;
    /** ms epoch when the loop was created. */
    startedAt: number;
    /** ms epoch of the last fire, absent until the first one. */
    lastFiredAt?: number;
    iterations: number;
    /** Set when the loop has finished, with why. */
    stoppedAt?: number;
    stoppedReason?: string;
};

export const MIN_INTERVAL_MS = 60_000; // one minute, the same floor cron has
export const MAX_INTERVAL_MS = 24 * 60 * 60_000;
export const LOOP_EXPIRY_MS = 7 * 24 * 60 * 60_000;
export const MAX_LOOP_ITERATIONS = 200;
export const MAX_PROMPT_LENGTH = 4000;

/**
 * Read "5m", "every 2 hours", "90s" out of what the user typed.
 *
 * Returns the interval and the prompt with the interval removed, because
 * `alma loop 5m check the deploy` should not re-send the words "5m" to the
 * model every five minutes.
 */
export function parseInterval(input: string): { intervalMs: number | null; prompt: string } {
    const text = input.trim();
    const units: Record<string, number> = { s: 1000, m: 60_000, h: 3_600_000, d: 86_400_000 };

    // Leading bare token: "5m check the deploy"
    const lead = text.match(/^(\d+)\s*([smhd])\b\s*/i);
    if (lead) {
        return { intervalMs: Number(lead[1]) * units[lead[2].toLowerCase()], prompt: text.slice(lead[0].length).trim() };
    }

    // Trailing clause: "check the deploy every 2 hours"
    const trail = text.match(/\s+every\s+(\d+)?\s*(second|minute|hour|day)s?\s*$/i);
    if (trail) {
        const n = trail[1] ? Number(trail[1]) : 1;
        const unit = { second: 1000, minute: 60_000, hour: 3_600_000, day: 86_400_000 }[trail[2].toLowerCase() as 'second'];
        return { intervalMs: n * unit, prompt: text.slice(0, text.length - trail[0].length).trim() };
    }

    return { intervalMs: null, prompt: text };
}

/** Round an interval into range, the way cron's one-minute granularity forces. */
export function normalizeInterval(intervalMs: number): number {
    const rounded = Math.round(intervalMs / 60_000) * 60_000;
    return Math.min(MAX_INTERVAL_MS, Math.max(MIN_INTERVAL_MS, rounded || MIN_INTERVAL_MS));
}

export function createLoop(prompt: string, intervalMs: number, now = Date.now()): LoopState {
    const trimmed = prompt.trim();
    if (!trimmed) throw new Error('A loop needs a prompt');
    return {
        prompt: trimmed.slice(0, MAX_PROMPT_LENGTH),
        intervalMs: normalizeInterval(intervalMs),
        startedAt: now,
        iterations: 0,
    };
}

export const isLoopActive = (loop: LoopState | null | undefined): boolean => !!loop && !loop.stoppedAt;

export type LoopDecision = { action: 'fire' } | { action: 'wait'; msRemaining: number } | { action: 'stop'; reason: string } | { action: 'none' };

/**
 * Should this loop fire right now?
 *
 * `busy` matters as much as the clock: a loop that fires into a thread already
 * generating would stack turns on top of each other. Claude Code solves this by
 * only firing between turns, and so does this — a missed slot is skipped rather
 * than queued, because ten missed polls should produce one check, not ten.
 */
export function decideLoopTick(loop: LoopState | null | undefined, opts: { now?: number; busy?: boolean } = {}): LoopDecision {
    const now = opts.now ?? Date.now();
    if (!isLoopActive(loop) || !loop) return { action: 'none' };

    if (now - loop.startedAt >= LOOP_EXPIRY_MS) {
        return { action: 'stop', reason: `Loop expired after 7 days (${loop.iterations} iterations).` };
    }
    if (loop.iterations >= MAX_LOOP_ITERATIONS) {
        return { action: 'stop', reason: `Loop stopped after ${MAX_LOOP_ITERATIONS} iterations.` };
    }

    const due = (loop.lastFiredAt ?? loop.startedAt) + loop.intervalMs;
    if (now < due) return { action: 'wait', msRemaining: due - now };
    if (opts.busy) return { action: 'wait', msRemaining: loop.intervalMs };

    return { action: 'fire' };
}

export function markFired(loop: LoopState, now = Date.now()): LoopState {
    return { ...loop, lastFiredAt: now, iterations: loop.iterations + 1 };
}

export function stopLoop(loop: LoopState, reason: string, now = Date.now()): LoopState {
    return { ...loop, stoppedAt: now, stoppedReason: reason };
}

/** How the interval reads back to a human. */
export function describeInterval(intervalMs: number): string {
    if (intervalMs % 86_400_000 === 0) return `${intervalMs / 86_400_000}d`;
    if (intervalMs % 3_600_000 === 0) return `${intervalMs / 3_600_000}h`;
    return `${Math.round(intervalMs / 60_000)}m`;
}
