/**
 * A client send is taken once per (thread, optimisticId).
 *
 * Every client stamps a send with `userMessageMetadata.optimisticId` and keeps
 * its bubble until the server echoes a row carrying that id. When the echo is
 * slow (a long thread whose turn prepares for half a minute, a busy main
 * process), a client used to send the same frame again after 15s. The server
 * took each copy as a new message: the first started the turn, the copies
 * landed on the now-busy thread as steers (or, on the personal main
 * conversation, as background runs of their own) — one message, the same
 * work done two or three times (Discord: pseudoyu, 0.4.1082).
 *
 * So a repeat of a send the server already took is not a message: no row, no
 * steer, no run. The sender gets the original row's message_added again so it
 * stops waiting. Retries, edits and regenerates branch the tree on purpose and
 * are never deduplicated here.
 */

/** The send's optimistic id, or null when the frame is not a plain new message. */
export function sendOptimisticId(data: {
    userMessage?: unknown;
    retryOfMessageId?: unknown;
    replaceMessageId?: unknown;
    regenerate?: unknown;
    userMessageMetadata?: unknown;
}): string | null {
    if (!data || !data.userMessage || data.retryOfMessageId || data.replaceMessageId || data.regenerate === true) return null;
    const meta = data.userMessageMetadata;
    if (!meta || typeof meta !== 'object') return null;
    const id = (meta as { optimisticId?: unknown }).optimisticId;
    if (typeof id !== 'string') return null;
    const trimmed = id.trim();
    return trimmed && trimmed.length <= 200 ? trimmed : null;
}

/**
 * The earliest row (since a time) carrying a send's optimistic id, other than
 * the row this very send wrote: the Go server's entry writes a claimed send's
 * user row before the frame reaches Node, and that row, found here, dropped
 * every plain send as its own repeat — the message sat there with no reply
 * until Regenerate (Discord: lxcontract, imile_caleb; 0.4.1433–0.4.1441).
 * Bound: thread id, since (ISO), optimistic id, the send's own row id or ''.
 */
export const OPTIMISTIC_ROW_SQL = `SELECT id FROM chat_messages
 WHERE thread_id = ? AND timestamp >= ? AND (CASE WHEN json_valid(metadata) THEN json_extract(metadata, '$.optimisticId') END) = ?
 AND id != ?
 ORDER BY timestamp ASC LIMIT 1`;

/** How long a taken send is remembered: far past any client's resend window. */
export const SEND_DEDUPE_TTL_MS = 30 * 60 * 1000;
const SEND_DEDUPE_MAX = 5000;

/**
 * The sends this process has taken, by thread and optimistic id. The row
 * itself is the lasting proof (findRecentMessageByOptimisticId); this set
 * covers the window before it is written, while the turn still prepares.
 */
export class SendDedupe {
    private taken = new Map<string, number>();

    constructor(
        private readonly ttlMs = SEND_DEDUPE_TTL_MS,
        private readonly now: () => number = Date.now
    ) {}

    private key(threadId: string, optimisticId: string): string {
        return `${threadId}\u0000${optimisticId}`;
    }

    /** True when this send was taken already (and not forgotten since). */
    has(threadId: string, optimisticId: string): boolean {
        const at = this.taken.get(this.key(threadId, optimisticId));
        if (at === undefined) return false;
        if (this.now() - at > this.ttlMs) {
            this.taken.delete(this.key(threadId, optimisticId));
            return false;
        }
        return true;
    }

    take(threadId: string, optimisticId: string): void {
        const now = this.now();
        if (this.taken.size >= SEND_DEDUPE_MAX) {
            for (const [k, at] of this.taken) {
                if (now - at > this.ttlMs || this.taken.size >= SEND_DEDUPE_MAX) this.taken.delete(k);
                else break;
            }
        }
        this.taken.set(this.key(threadId, optimisticId), now);
    }

    /** The send wrote nothing (it failed): a resend of it is a new send. */
    forget(threadId: string, optimisticId: string): void {
        this.taken.delete(this.key(threadId, optimisticId));
    }
}
