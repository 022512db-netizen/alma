/**
 * `alma thread notify`: put a plain-text message into a thread from outside,
 * without asking the model for anything.
 *
 * A background monitor (an SSH tunnel watchdog, a deploy hook) wants its alerts
 * to land in the thread that set it up, next to the earlier context, and the
 * thing it monitors may be the model connection itself, so the alert cannot
 * depend on a model reply (Discord DM: Been). The notice is stored as an
 * assistant row with one text part (so every client shows it as before),
 * marked `metadata.threadNotice`.
 *
 * The model must not see it as part of its own earlier reply: appended after
 * the last assistant message, Anthropic merges the two into one assistant
 * turn, so the reply that ended the cached prefix grew extra text and a long
 * thread on a Claude subscription wrote its whole history to the cache again
 * (Discord: pseudoyu). `noticesForModel` hands a marked notice to the model as
 * a user-role message of its own instead, after the reply, so everything
 * before it stays byte for byte what the last request sent; `--no-context`
 * (`noContext`) keeps it out of the model's context entirely.
 */
import type { UIMessage } from 'ai';

export const THREAD_NOTICE_MAX_LENGTH = 8000;

export class ThreadNoticeError extends Error {
    constructor(
        public readonly status: number,
        message: string
    ) {
        super(message);
    }
}

export function parseThreadNotice(body: unknown): string {
    const text = body && typeof body === 'object' ? (body as Record<string, unknown>).text : undefined;
    if (typeof text !== 'string' || !text.trim()) throw new ThreadNoticeError(400, 'text required');
    if (text.length > THREAD_NOTICE_MAX_LENGTH) {
        throw new ThreadNoticeError(400, `text must be at most ${THREAD_NOTICE_MAX_LENGTH} characters`);
    }
    return text.trim();
}

/** `noContext: true` keeps the notice out of the model's context. */
export function threadNoticeNoContext(body: unknown): boolean {
    return !!body && typeof body === 'object' && (body as Record<string, unknown>).noContext === true;
}

/** The stored row of a notice (the Go server writes the same JSON, b29.go writeNotice). */
export function threadNoticeMessage(id: string, text: string, noContext: boolean): UIMessage {
    return {
        id,
        role: 'assistant',
        parts: [{ type: 'text', text }],
        metadata: noContext ? { threadNotice: true, noContext: true } : { threadNotice: true },
    };
}

/** What the model reads in place of a notice, as the user-role message it gets. */
export const THREAD_NOTICE_MODEL_PREFIX = '[Thread notice — posted by an outside process with `alma thread notify`, not typed by the user]';

function noticeMeta(message: UIMessage): { noContext: boolean } | null {
    const meta = message.metadata as Record<string, unknown> | undefined;
    if (message.role !== 'assistant' || !meta || typeof meta !== 'object' || meta.threadNotice !== true) return null;
    return { noContext: meta.noContext === true };
}

/**
 * A turn's history as the model reads it: each marked notice becomes a
 * user-role message of its own (or is left out with `noContext`). Unmarked
 * notices written before the marker stay as they were (they are already part
 * of cached prefixes). Returns the same array when there is no notice.
 */
export function noticesForModel(messages: UIMessage[]): UIMessage[] {
    if (!messages.some(m => m && noticeMeta(m))) return messages;
    const out: UIMessage[] = [];
    for (const message of messages) {
        const meta = message && noticeMeta(message);
        if (!meta) {
            out.push(message);
            continue;
        }
        if (meta.noContext) continue;
        const text = (message.parts ?? [])
            .map(p => (p?.type === 'text' && typeof (p as { text?: unknown }).text === 'string' ? (p as { text: string }).text : ''))
            .filter(Boolean)
            .join('\n\n');
        if (!text) continue;
        out.push({ id: message.id, role: 'user', parts: [{ type: 'text', text: `${THREAD_NOTICE_MODEL_PREFIX}\n\n${text}` }] });
    }
    return out;
}
