/**
 * Scheduled send: a message the thread sends by itself at a chosen time.
 *
 * The case it is for: a turn stopped on a usage limit ("resets at 3pm"), and
 * the user wants "继续" sent the moment it resets instead of watching the
 * clock. It is a one-shot Loop: persisted on the thread (metadata.scheduledSend),
 * so it survives a restart and every window and phone sees it, and fired by the
 * server, so it goes out with the window closed.
 *
 * One per thread. Setting another replaces it; it is cleared when it is sent or
 * cancelled. A due send waits while the thread is generating and goes out when
 * it is idle, since firing into a live turn would stack turns. One that came
 * due while Alma was off goes out when it starts.
 *
 * Everything here is pure: what to send and when. Sending belongs to the server.
 *
 * Mirrored by server-go/internal/server/g22_scheduledsend.go (the boot scan):
 * change both together.
 */

export type ScheduledSend = {
    /** The message sent, "继续" unless the user typed something else. */
    text: string;
    /** ms epoch when it goes out. */
    at: number;
    /** ms epoch when it was set. */
    createdAt: number;
};

export const MAX_TEXT_LENGTH = 4000;
/** Further ahead than this is a typo, not a plan. */
export const MAX_AHEAD_MS = 30 * 24 * 60 * 60_000;

/** The thread's scheduled send from its metadata, null when there is none. */
export function readScheduledSend(metadata: unknown): ScheduledSend | null {
    if (!metadata || typeof metadata !== 'object' || Array.isArray(metadata)) return null;
    const s = (metadata as Record<string, unknown>).scheduledSend as Partial<ScheduledSend> | null | undefined;
    if (!s || typeof s !== 'object') return null;
    if (typeof s.text !== 'string' || !s.text.trim()) return null;
    if (typeof s.at !== 'number' || !Number.isFinite(s.at)) return null;
    return { text: s.text, at: s.at, createdAt: typeof s.createdAt === 'number' ? s.createdAt : s.at };
}

/**
 * A new scheduled send from a request body: `text` and `at` (ms epoch or an
 * ISO string). A time already past is now: "send now" is the same call.
 */
export function createScheduledSend(body: unknown, now: number): { send: ScheduledSend } | { error: string } {
    const b = (body && typeof body === 'object' ? body : {}) as Record<string, unknown>;
    const text = String(b.text ?? '').trim();
    if (!text) return { error: 'text is required' };
    if (text.length > MAX_TEXT_LENGTH) return { error: `text is longer than ${MAX_TEXT_LENGTH} characters` };
    const at = parseAt(b.at);
    if (at === null) return { error: 'at must be a time (ms epoch or ISO 8601)' };
    if (at - now > MAX_AHEAD_MS) return { error: 'at is more than 30 days ahead' };
    return { send: { text, at: Math.max(at, now), createdAt: now } };
}

function parseAt(v: unknown): number | null {
    if (typeof v === 'number') return Number.isFinite(v) && v > 0 ? Math.round(v) : null;
    if (typeof v === 'string' && v.trim()) {
        const n = Number(v);
        if (Number.isFinite(n) && n > 0) return Math.round(n);
        const t = Date.parse(v);
        return Number.isFinite(t) ? t : null;
    }
    return null;
}

/** What the scheduler does with one thread's send at `now`. */
export function decideScheduledSend(s: ScheduledSend, now: number, opts: { busy: boolean }): 'wait' | 'hold' | 'send' {
    if (s.at > now) return 'wait';
    return opts.busy ? 'hold' : 'send';
}

/** How long the scheduler sleeps before looking again: the soonest send, at most a minute, at least a second. */
export function nextCheckDelay(sends: ScheduledSend[], now: number, opts: { holding: boolean }): number | null {
    if (sends.length === 0) return null;
    // A due send held by a live turn is looked at again soon, so it goes out
    // right after the turn ends rather than up to a minute later.
    if (opts.holding) return 3_000;
    const soonest = Math.min(...sends.map(s => s.at));
    return Math.min(60_000, Math.max(1_000, soonest - now));
}
