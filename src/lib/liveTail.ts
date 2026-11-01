import type { ChatMessage } from '@/types/chat';

type Row = { metadata?: ChatMessage['metadata'] | null; message: Pick<ChatMessage['message'], 'role'> };

/**
 * A message inserted into a running turn (a "steer") is persisted and shown at
 * the end of the list right away, but the reply above it keeps streaming
 * until the server folds the message in at the next step boundary. Treating
 * that inserted row as the live tail made the still-streaming reply look
 * finished: its activity rail folded shut and its orb row went away, a large
 * height drop above the viewport that threw the view far up the thread
 * (Discord: ferock). While a turn is running, trailing steer rows are passed
 * over so the reply that is actually generating stays the live tail.
 */
export function isSteeringRow(row: Row): boolean {
    return row.message.role === 'user' && row.metadata?.steering === true;
}

/** Index of the row that is the live reply: not a compaction indicator and, while loading, not a pending steer. */
export function findLiveTailIndex(rows: readonly Row[], isLoading: boolean): number {
    for (let i = rows.length - 1; i >= 0; i--) {
        const row = rows[i];
        // An auto-compaction during a running turn appends its indicator after
        // the reply that is still generating; it is never the live tail.
        if (row.metadata?.isCompactionIndicator === true) continue;
        if (isLoading && isSteeringRow(row)) continue;
        return i;
    }
    // Nothing but steers (cannot happen in a real thread): fall back to the
    // last non-compaction row so the old behaviour holds.
    for (let i = rows.length - 1; i >= 0; i--) {
        if (rows[i].metadata?.isCompactionIndicator !== true) return i;
    }
    return rows.length - 1;
}

/**
 * The running turn starts at the last user message that opened it; deleting
 * anything before it must not stop the reply that is still generating. A
 * steer joins the running turn rather than opening a new one.
 */
export function findLiveTurnStartIndex(rows: readonly Row[], isLoading: boolean): number {
    let fallback = -1;
    for (let i = rows.length - 1; i >= 0; i--) {
        const row = rows[i];
        if (row.message.role !== 'user') continue;
        if (isLoading && isSteeringRow(row)) {
            if (fallback === -1) fallback = i;
            continue;
        }
        return i;
    }
    return fallback === -1 ? 0 : fallback;
}
