/**
 * `alma thread notify`: put a plain-text message into a thread from outside,
 * without asking the model for anything.
 *
 * A background monitor (an SSH tunnel watchdog, a deploy hook) wants its alerts
 * to land in the thread that set it up, next to the earlier context, and the
 * thing it monitors may be the model connection itself, so the alert cannot
 * depend on a model reply (Discord DM: Been). The notice is stored as an
 * assistant message with one text part, like a delivered file, and the agent
 * sees it on the next turn.
 */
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
