import type { ChatMessageMetadata, ChatMessageReplyTo } from '../database-schema';
import type { PersonalNoticeMeta } from './personalAgent';

/**
 * The UI message id a keyed notice is saved under. Go sends the queued
 * notice's key with every retry of it, and one key is one row, so a retry
 * finds the message an earlier, timed-out call already saved (Discord: 顺子,
 * one completion report posted 28 times). null: no usable key.
 */
export function noticeMessageId(noticeId: unknown): string | null {
    return typeof noticeId === 'string' && /^[A-Za-z0-9_-]{8,64}$/.test(noticeId) ? `pn-${noticeId}` : null;
}

export interface NoticeStore<M extends { id: string }> {
    threadActivePath(threadId: string): unknown[] | null;
    /** The saved row, by its database id (`${threadId}--${uiId}`). */
    getMessageById(id: string): M | null | undefined;
    /** Optional burst-dedup check: returns an existing recent tail notice id if identical text was just posted. */
    findRecentDuplicate?(threadId: string, text: string): string | null;
    busy(threadId: string): boolean;
    generateId(): string;
    addMessage(
        threadId: string,
        message: { id: string; role: 'assistant'; parts: { type: 'text'; text: string }[] },
        options: { parentId: string | null; appendToActivePath: true; metadata: ChatMessageMetadata }
    ): M;
    broadcast(saved: M): void;
}

/**
 * Appends a personal-agent notice to the thread; null when the thread is
 * gone or mid-turn (the caller tries later). With a key, a notice already
 * saved under it answers its id again and posts nothing. The lookup and the
 * insert run in one synchronous stretch, so overlapping retries of a call
 * that timed out on Go's side cannot both insert.
 */
export function postPersonalNotice<M extends { id: string }>(
    store: NoticeStore<M>,
    threadId: string,
    text: string,
    meta: PersonalNoticeMeta,
    quote: ChatMessageReplyTo | null | undefined,
    noticeId?: string
): string | null {
    const keyed = noticeMessageId(noticeId);
    if (keyed) {
        const existing = store.getMessageById(`${threadId}--${keyed}`);
        if (existing) return existing.id;
    }
    const activePath = store.threadActivePath(threadId);
    if (!activePath || store.busy(threadId)) return null;
    const recentDup = store.findRecentDuplicate?.(threadId, text);
    if (recentDup) return recentDup;
    const saved = store.addMessage(
        threadId,
        { id: keyed ?? store.generateId(), role: 'assistant', parts: [{ type: 'text', text }] },
        {
            parentId: (activePath.at(-1) as string | undefined) ?? null,
            appendToActivePath: true,
            metadata: { personal: meta, ...(quote ? { replyTo: quote } : {}) },
        }
    );
    store.broadcast(saved);
    return saved.id;
}
