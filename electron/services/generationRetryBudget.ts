// Retry budget for one turn's transient provider failures (dropped stream,
// 5xx/429, inactivity or header timeout).
//
// The budget counts CONSECUTIVE failures, not failures over the whole turn: a
// failed attempt that persisted new work (a tool step, a partial reply) proves
// the provider is reachable, so the next failure starts a fresh streak. A turn
// that runs for hours used to die on its third unrelated hiccup, losing the
// rest of a long agentic task to a counter that never went down. A separate
// cap on all failures keeps a provider that drops every stream after one step
// from retrying forever.

export const GENERATION_RETRY_MAX = 6; // consecutive failures with no progress in between
export const GENERATION_RETRY_TOTAL_MAX = 24; // all failures in one turn
export const GENERATION_RETRY_BASE_DELAY_MS = 1000;
export const GENERATION_RETRY_MAX_DELAY_MS = 30_000;

export class GenerationRetryBudget {
    private consecutive = 0;
    private total = 0;

    /** Records a failure. False when the budget is spent and the turn should fail. */
    fail(): boolean {
        this.consecutive++;
        this.total++;
        return this.consecutive < GENERATION_RETRY_MAX && this.total < GENERATION_RETRY_TOTAL_MAX;
    }

    /** Lifecycle slice D1: goes on from the counts Go's retries reached. */
    static from(consecutive: number, total: number): GenerationRetryBudget {
        const b = new GenerationRetryBudget();
        b.consecutive = Math.max(0, Math.floor(consecutive) || 0);
        b.total = Math.max(0, Math.floor(total) || 0);
        return b;
    }

    /** The failed attempt persisted new messages: the next failure starts a new streak. */
    progressed(): void {
        this.consecutive = 0;
    }

    /** The current streak's length, for logs (1 after the first failure). */
    get attempt(): number {
        return this.consecutive;
    }

    get failures(): number {
        return this.total;
    }

    /** Exponential backoff for the current streak: 1s, 2s, 4s, … capped at 30s. */
    backoffMs(): number {
        const n = Math.max(1, this.consecutive);
        return Math.min(GENERATION_RETRY_BASE_DELAY_MS * 2 ** (n - 1), GENERATION_RETRY_MAX_DELAY_MS);
    }
}
