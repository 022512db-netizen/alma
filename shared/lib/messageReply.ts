/**
 * Telegram-style replies: one message pointing at an earlier one.
 *
 * Shared by both processes. The renderer builds a `replyTo` when the user
 * picks "Reply"; the server normalizes whatever a client sends (desktop, iOS
 * over the relay) before it is stored; the compaction view turns a stored
 * `replyTo` into the quote the model reads in front of that user turn.
 *
 * The excerpt is a SNAPSHOT of the original's text: compaction and trimming
 * remove the original from the list, and the reply must still say what it
 * answered.
 */

import type { ChatMessageReplyTo } from '../../electron/database-schema';

/** Characters of the original kept in the snapshot. */
export const REPLY_EXCERPT_MAX = 280;

const MAX_ID_LENGTH = 200;

/**
 * Plain one-line text for a quote: no injected context blocks, no thinking,
 * mentions as `@label`, whitespace collapsed, clipped with an ellipsis.
 */
export function replyExcerpt(text: string, max = REPLY_EXCERPT_MAX): string {
    const cleaned = text
        // Context the client injects in front of the typed text (file quotes,
        // Appshot / picked-element blocks) and model-only tags.
        .replace(/<quote>[\s\S]*?<\/quote>/g, ' ')
        .replace(/<appshot\b[^>]*>[\s\S]*?<\/appshot>/g, ' ')
        .replace(/<picked-element\b[^>]*>[\s\S]*?<\/picked-element>/g, ' ')
        .replace(/<system-reminder>[\s\S]*?<\/system-reminder>/g, ' ')
        .replace(/<think>[\s\S]*?(<\/think>|$)/g, ' ')
        // `@[label](alma://kind/id)` reference tokens read as `@label`.
        .replace(/@\[([^\]\n]+)\]\(alma:\/\/[^)\s]+\)/g, '@$1')
        // Markdown furniture that means nothing on one line.
        .replace(/```[^\n]*\n?/g, ' ')
        .replace(/^\s{0,3}(#{1,6}|>|[-*+]|\d+\.)\s+/gm, '')
        .replace(/\s+/g, ' ')
        .trim();
    if (cleaned.length <= max) return cleaned;
    return `${cleaned.slice(0, max - 1).trimEnd()}…`;
}

/** The `replyTo` for answering `message`, or null when it can't be pointed at yet. */
export function buildReplyTo(message: { id: string; threadId: string; role: string; text: string }): ChatMessageReplyTo | null {
    // An optimistic bubble's id is replaced by the server row's: a reply to
    // it would point at nothing once the real row lands.
    if (!message.id || message.id.startsWith('optimistic-')) return null;
    if (message.role !== 'user' && message.role !== 'assistant') return null;
    return { messageId: message.id, threadId: message.threadId, role: message.role, excerpt: replyExcerpt(message.text) };
}

/** A well-formed `replyTo` from untrusted input, or undefined. */
export function normalizeReplyTo(value: unknown): ChatMessageReplyTo | undefined {
    if (!value || typeof value !== 'object') return undefined;
    const v = value as Record<string, unknown>;
    const messageId = typeof v.messageId === 'string' ? v.messageId.trim() : '';
    const threadId = typeof v.threadId === 'string' ? v.threadId.trim() : '';
    if (!messageId || messageId.length > MAX_ID_LENGTH || threadId.length > MAX_ID_LENGTH || messageId.startsWith('optimistic-')) return undefined;
    const role = v.role === 'user' ? 'user' : 'assistant';
    const excerpt = typeof v.excerpt === 'string' ? replyExcerpt(v.excerpt) : '';
    return { messageId, threadId, role, excerpt };
}

/**
 * Client metadata with its `replyTo` validated: kept normalized when valid,
 * dropped when not. Everything else passes through untouched.
 */
export function withNormalizedReplyTo<T extends Record<string, unknown> | undefined>(metadata: T): T {
    if (!metadata || !('replyTo' in metadata)) return metadata;
    const { replyTo, ...rest } = metadata;
    const normalized = normalizeReplyTo(replyTo);
    return (normalized ? { ...rest, replyTo: normalized } : rest) as T;
}

/**
 * What the model reads in front of a user turn that replies to an earlier
 * message. Built from the stored snapshot, so it is identical on every
 * request (cache-stable) and survives compaction of the original.
 */
export interface ChatMessageCite {
    messageId: string;
    threadId?: string;
    role?: 'user' | 'assistant';
    text: string;
    /** The user's reply to this passage alone (desktop's per-quote reply box). */
    note?: string;
}

/** Characters of a cite's note kept. */
export const CITE_NOTE_MAX = 4000;

/** Well-formed multi-quote `cites` from untrusted metadata. */
export function normalizeCites(value: unknown): ChatMessageCite[] {
    if (!Array.isArray(value)) return [];
    const out: ChatMessageCite[] = [];
    for (const item of value) {
        if (!item || typeof item !== 'object') continue;
        const v = item as Record<string, unknown>;
        const messageId = typeof v.messageId === 'string' ? v.messageId.trim() : '';
        const threadId = typeof v.threadId === 'string' ? v.threadId.trim() : '';
        if (!messageId || messageId.length > MAX_ID_LENGTH || threadId.length > MAX_ID_LENGTH || messageId.startsWith('optimistic-')) continue;
        const text = typeof v.text === 'string' ? replyExcerpt(v.text) : '';
        if (!text) continue;
        const role = v.role === 'user' ? 'user' : v.role === 'assistant' ? 'assistant' : undefined;
        const note = typeof v.note === 'string' ? v.note.trim().slice(0, CITE_NOTE_MAX) : '';
        out.push({ messageId, ...(threadId ? { threadId } : {}), ...(role ? { role } : {}), text, ...(note ? { note } : {}) });
    }
    return out;
}

export function replyContextText(replyTo: ChatMessageReplyTo): string {
    const whose = replyTo.role === 'assistant' ? 'your (the assistant’s) earlier message' : 'their own earlier message';
    const body = replyTo.excerpt ? replyTo.excerpt : '(no text — an attachment or tool output)';
    return `[The user is replying to ${whose} (message id ${replyTo.messageId}). Quoted excerpt:\n> ${body}\n"This"/"that" in their message refers to the quoted message.]`;
}

/** Context note for a user turn carrying multiple quoted passages (`metadata.cites`). */
export function citesContextText(cites: readonly ChatMessageCite[], fallbackRole: 'user' | 'assistant' = 'assistant'): string {
    const lines = cites.map((c, i) => {
        const role = c.role ?? fallbackRole;
        const whose = role === 'assistant' ? 'your (the assistant’s) earlier message' : 'their own earlier message';
        const reply = c.note ? `\nThe user's reply to this passage: ${c.note}` : '';
        return `${i + 1}. ${whose} (message id ${c.messageId}):\n> ${c.text}${reply}`;
    });
    const noted = cites.some((c) => c.note);
    if (noted) {
        const what = cites.length === 1 ? 'a passage' : `${cites.length} passages`;
        return `[The user is quoting ${what} from earlier messages, with a reply under each one they answered:\n${lines.join('\n')}\nEach reply is about the passage above it; answer them one by one. Their message may repeat the replies as numbered lines.]`;
    }
    return `[The user is quoting ${cites.length} passages from earlier messages:\n${lines.join('\n')}\n"This"/"that" in their message refers to these quoted passages.]`;
}

/** Context note for metadata carrying `cites` (>1) or `replyTo`, or null. */
export function replyOrCitesContextText(metadata: Record<string, unknown> | null | undefined): string | null {
    if (!metadata) return null;
    const replyTo = normalizeReplyTo(metadata.replyTo);
    const cites = normalizeCites(metadata.cites);
    if (cites.length > 1 || cites.some((c) => c.note)) {
        return citesContextText(cites, replyTo?.role ?? 'assistant');
    }
    return replyTo ? replyContextText(replyTo) : null;
}
