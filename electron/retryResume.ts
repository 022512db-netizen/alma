import type { UIMessage } from 'ai';

/**
 * A generation retry has to resume from what the dead attempt already did.
 *
 * The in-progress assistant message is persisted mid-stream and a retryable
 * error (STREAM_INACTIVITY_TIMEOUT, a 429, a provider 5xx) does not roll it
 * back -- only LLM_EMPTY_STREAM discards it. What was missing was the read:
 * the prompt array is built once, before the generation closure is defined, so
 * every retry re-sent the bare user message. A timeout forty minutes into a
 * turn threw away every tool call made so far and restarted cold, from `ls`,
 * on whatever budget was left.
 *
 * These two helpers are the pure half of that fix.
 */

/**
 * Rows in the active path up to (not including) the message being retried.
 *
 * A retry-of-message replaces that message, so it and anything after it must
 * never re-enter the prompt. Index 0 is left alone deliberately: a "retry" of
 * the first row would otherwise slice the thread down to nothing.
 */
export function sliceBeforeRetriedMessage<T extends { id: string }>(rows: T[], retryOfMessageId?: string | null): T[] {
    if (!retryOfMessageId) return rows;
    const retryIndex = rows.findIndex(row => row.id === retryOfMessageId);
    return retryIndex > 0 ? rows.slice(0, retryIndex) : rows;
}

/**
 * The messages that appeared since the prompt array was last built.
 *
 * Folding these in is deliberately additive rather than a rebuild: the live
 * array carries edits that exist nowhere in the database -- stripped channel
 * context, the screen snippet prepended to the last user message -- and
 * rebuilding it would silently drop them.
 */
export function messagesToFoldInOnRetry(known: ReadonlySet<string>, effective: UIMessage[]): UIMessage[] {
    return effective.filter(message => {
        if (known.has(message.id)) return false;
        // An assistant row with no parts is not context, and an empty content
        // block is exactly what strict providers reject.
        return Array.isArray(message.parts) && message.parts.length > 0;
    });
}

/**
 * Which row a "regenerate from the end of the conversation" should replace.
 *
 * That request names no message (the thread ends on the user's turn), so it
 * never tripped the edit/retry supersede guard: clicking Regenerate again
 * after a network error, while the first retry was still streaming, started
 * a second and a third turn beside it (Discord: three parallel runs, three
 * final replies). While a turn is live, the regenerate is a retry of that
 * turn's in-flight assistant row -- the superseded turn stops and its row is
 * replaced instead of a new reply stacking after it. Null means nothing to
 * replace: an idle thread, or a live turn that has not written its row yet.
 */
export function regenerateRetryTarget(opts: {
    regenerate?: boolean;
    retryOfMessageId?: string | null;
    replaceMessageId?: string | null;
    generating: boolean;
    inflightMessageStorageId?: string | null;
}): string | null {
    if (!opts.regenerate || !opts.generating) return null;
    if (opts.retryOfMessageId || opts.replaceMessageId) return null;
    return opts.inflightMessageStorageId || null;
}
