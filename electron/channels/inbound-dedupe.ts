/**
 * Bounded seen-set for inbound channel-message idempotency.
 *
 * Every channel transport is at-least-once in practice: WeChat's getupdates
 * long-poll redelivers on cursor races, Telegram replays when the process
 * dies before the offset advances, Discord resumes can replay dispatches.
 * Without a per-message-id guard, one redelivery persists the SAME user
 * message twice — two real rows, consecutive depths, seconds apart (the
 * "duplicate user message in an old thread" family; verified specimens in
 * production DBs carried identical [msg:om_...] ids on both rows).
 *
 * Semantics mirror feishu-bot's proven inline `processedEvents` pattern:
 * remember the last `limit` ids, trim to half when exceeded. In-memory only —
 * covers the seconds-scale redelivery window, which is where duplicates
 * actually happen; a restart replay lands in a fresh set but transports
 * resume from persisted cursors/offsets there.
 */
export class BoundedSeenSet {
    private seen = new Set<string>();

    constructor(private readonly limit = 1000) {}

    has(id: string): boolean {
        return this.seen.has(id);
    }

    /** Returns true when the id was already seen (caller should skip). Marks it seen otherwise. */
    checkAndMark(id: string): boolean {
        if (this.seen.has(id)) return true;
        this.seen.add(id);
        if (this.seen.size > this.limit) {
            this.seen = new Set(Array.from(this.seen).slice(-Math.floor(this.limit / 2)));
        }
        return false;
    }
}
