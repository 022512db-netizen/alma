/**
 * The time a thread's turn spends waiting on the person at the screen (a
 * tool approval card): the turn's clocks (the per-tool timeout, the stream
 * watchdog, the 4 h cap) count active time only, so a card left open while
 * the user is away does not fail a long task. Go's
 * server-go/internal/userwait is the same rule for the turns Go runs.
 */

interface ThreadWait {
    open: number;
    since: number;
    total: number;
}

const waits = new Map<string, ThreadWait>();

/** Marks a wait in threadId; the return ends it (once). */
export function beginUserWait(threadId: string | undefined): () => void {
    if (!threadId) return () => {};
    let w = waits.get(threadId);
    if (!w) {
        w = { open: 0, since: 0, total: 0 };
        waits.set(threadId, w);
    }
    if (w.open === 0) w.since = Date.now();
    w.open++;
    const entry = w;
    let ended = false;
    return () => {
        if (ended) return;
        ended = true;
        entry.open--;
        if (entry.open === 0) entry.total += Date.now() - entry.since;
    };
}

export interface UserWaitState {
    waiting: boolean;
    /** All the thread's waits so far, the open one included (ms). */
    total: number;
}

export function userWaitState(threadId: string | undefined): UserWaitState {
    const w = threadId ? waits.get(threadId) : undefined;
    if (!w) return { waiting: false, total: 0 };
    return { waiting: w.open > 0, total: w.total + (w.open > 0 ? Date.now() - w.since : 0) };
}

/** How often a clock that came due during a wait looks again (its own length when shorter). */
export const USER_WAIT_RECHECK_MS = 30_000;

/**
 * setTimeout on active time: fn runs once ms have passed outside the
 * thread's waits on its user. The return cancels it. With no state it is a
 * plain timer.
 */
export function afterActive(ms: number, state: (() => UserWaitState) | undefined, fn: () => void, recheckMs = USER_WAIT_RECHECK_MS): () => void {
    if (!state) {
        const t = setTimeout(fn, ms);
        return () => clearTimeout(t);
    }
    const start = Date.now();
    const base = state().total;
    const recheck = Math.min(recheckMs, ms);
    let timer: ReturnType<typeof setTimeout> | null = null;
    let stopped = false;
    const tick = () => {
        if (stopped) return;
        const { waiting, total } = state();
        let remaining = ms - (Date.now() - start - (total - base));
        if (!waiting && remaining <= 0) {
            stopped = true;
            fn();
            return;
        }
        if (waiting && remaining < recheck) remaining = recheck;
        timer = setTimeout(tick, remaining);
    };
    timer = setTimeout(tick, ms);
    return () => {
        stopped = true;
        if (timer) clearTimeout(timer);
    };
}
