// A model can loop inside its reasoning (Gemini, X: Xezn_w): the same
// passage over and over, collapsed out of sight, until the output limit.
// The guard stops the turn when the end of a reasoning part has become one
// passage repeated verbatim. It only reads exact repetition, and only a
// long run of it, so thinking that circles back in its own words is left
// alone. Mirrors server-go/internal/turns/reasoningloop.go (which counts
// UTF-8 bytes where this counts UTF-16 units; the thresholds are loose).

const LOOP_WINDOW = 32 << 10; // the tail of the reasoning that is read
const LOOP_NEEDLE = 200; // the last units, looked for further back
const LOOP_MIN_SPAN = 4000; // units of exact repetition that count as a loop
const LOOP_MIN_REPEATS = 4; // and at least this many copies of the passage
const LOOP_CHECK_EVERY = 512; // units of new reasoning between checks

/** No digits or network words, so retry classification never takes it for a transient error. */
export const REASONING_LOOP_MESSAGE = 'The model kept repeating the same passage while thinking, so the reply was stopped. Try again, or pick another model.';

export class ReasoningLoopError extends Error {
    constructor() {
        super(REASONING_LOOP_MESSAGE);
        this.name = 'ReasoningLoopError';
    }
}

/** Whether text ends in one passage repeated verbatim: LOOP_MIN_REPEATS copies over LOOP_MIN_SPAN units. */
export function reasoningLooping(text: string): boolean {
    const s = text.length > LOOP_WINDOW ? text.slice(text.length - LOOP_WINDOW) : text;
    const n = s.length;
    if (n < LOOP_MIN_SPAN) return false;
    // The smallest shift at which the last LOOP_NEEDLE units occur again is the passage's length.
    const needle = s.slice(n - LOOP_NEEDLE);
    const i = s.lastIndexOf(needle, n - LOOP_NEEDLE - 1);
    if (i < 0) return false;
    const period = n - LOOP_NEEDLE - i;
    let j = n - period - 1;
    while (j >= 0 && s.charCodeAt(j) === s.charCodeAt(j + period)) j--;
    const span = n - (j + 1);
    return span >= LOOP_MIN_SPAN && span >= LOOP_MIN_REPEATS * period;
}

type PartLike = { type?: string; state?: string; text?: string };

/** One stream call's guard: check(parts) returns the error once a streaming reasoning part loops. */
export function createReasoningLoopGuard(): { check(parts: readonly PartLike[] | undefined): ReasoningLoopError | null } {
    const checked = new Map<number, number>();
    return {
        check(parts) {
            if (!parts) return null;
            for (let i = 0; i < parts.length; i++) {
                const p = parts[i];
                const text = p?.text;
                if (p?.type !== 'reasoning' || p.state !== 'streaming' || typeof text !== 'string' || text.length < LOOP_MIN_SPAN) continue;
                const last = checked.get(i);
                if (last !== undefined && text.length - last < LOOP_CHECK_EVERY) continue;
                checked.set(i, text.length);
                if (reasoningLooping(text)) return new ReasoningLoopError();
            }
            return null;
        },
    };
}
