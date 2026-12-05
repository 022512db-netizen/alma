/**
 * Which user message a personal-agent message answers, as a Telegram-style
 * `replyTo` (same data as a user's own reply: shared/lib/messageReply.ts).
 *
 * Pure: the server hands in the thread's active path; nothing here reads the
 * database. Two callers want different things:
 *
 *   • A result the user waited for (a dispatched job, a routine they asked
 *     for) ALWAYS quotes what they asked: they see the result and know which
 *     task it was, wherever it lands.
 *   • An ordinary reply quotes only when it is not right under the message it
 *     answers — after a side reply, a steer or a notice landed in between.
 *     Right under it, a quote would just repeat the bubble above.
 *
 * Messages the agent says on its own (a check-in, a notice about mail, the
 * budget) never get a replyTo: nobody asked.
 */

import type { ChatMessageReplyTo } from '../database-schema';
import { buildReplyTo } from '../../shared/lib/messageReply';
import { DUPLICATE_REPLY_WINDOW_MS, isHiddenDuplicateReply, isNearDuplicateReply } from '../../shared/lib/duplicateReply';
import { isNoOutputNotice, isNoOutputSentinel } from '../../shared/lib/noOutputReply';

/** The fields of a stored message row this needs (ChatMessage). */
export interface PathRow {
    id: string;
    message: { role?: string; parts?: unknown };
    metadata?: object | null;
    /** ISO time the row was written (chat_messages.created_at). */
    createdAt?: string | null;
}

function rowText(row: PathRow): string {
    const parts = Array.isArray(row.message?.parts) ? (row.message.parts as { type?: string; text?: unknown }[]) : [];
    return parts
        .filter(p => p?.type === 'text' && typeof p.text === 'string')
        .map(p => p.text as string)
        .join('\n')
        .trim();
}

/**
 * A request the user made: their own words, not a turn the system wrote in
 * their place (the keep-your-promise nudge, an approval resume, a routine's
 * prompt). Attachments-only messages count: the user still asked.
 */
export function isUserRequest(row: PathRow | undefined): boolean {
    if (!row || row.message?.role !== 'user') return false;
    const meta = (row.metadata ?? {}) as Record<string, unknown>;
    if (meta.personalNudge || meta.personalApprovalId || meta.personalRunId) return false;
    const text = rowText(row);
    if (/^\[(System|System Event - CronJob|The user approved request)\b/.test(text)) return false;
    const parts = Array.isArray(row.message?.parts) ? row.message.parts : [];
    return text.length > 0 || parts.length > 0;
}

/**
 * The user's latest words on `path`, to answer in their language. Skips turns
 * the system wrote in their place and messages with no text (an image alone).
 */
export function latestUserText(path: readonly PathRow[]): string | null {
    for (let i = path.length - 1; i >= 0; i--) {
        if (!isUserRequest(path[i])) continue;
        const text = rowText(path[i]);
        if (text) return text;
    }
    return null;
}

export interface ReplyTargetOptions {
    /** The user message being answered, when the caller knows it. */
    to?: string;
    /** Else: the nearest user request before this message (or the end of the path). */
    before?: string;
    /** Quote even when the request is the row right above. */
    always?: boolean;
}

/**
 * A message the user sent while a turn was running that is answered on its
 * own, outside that turn: a side reply and, for work, a background run that
 * quotes it (server.ts forkBusyMainTurn). The turn it interrupted still
 * answers the message that started it, so a reply looking back for "the
 * nearest request" passes over it — otherwise the first message's answer
 * quotes the second, and the first reads as never answered.
 */
function isHandledApart(row: PathRow): boolean {
    const meta = (row.metadata ?? {}) as Record<string, unknown>;
    return typeof meta.personalDispatch === 'string' || meta.personalBusy === true;
}

/** The `replyTo` for a message answering a request on `path`, or null. */
export function pickReplyTarget(path: readonly PathRow[], threadId: string, opts: ReplyTargetOptions = {}): ChatMessageReplyTo | null {
    let target = -1;
    // Where the answering message is (or will be appended).
    let at = path.length;
    if (opts.before) {
        const i = path.findIndex(r => r.id === opts.before);
        if (i >= 0) at = i;
    }
    if (opts.to) {
        target = path.findIndex(r => r.id === opts.to);
        // The answered message is gone (deleted, another branch): nothing to quote.
        if (target < 0 || !isUserRequest(path[target])) return null;
        if (opts.before && target >= at) return null;
    } else {
        for (let i = at - 1; i >= 0; i--) {
            if (isUserRequest(path[i]) && !isHandledApart(path[i])) {
                target = i;
                break;
            }
        }
        if (target < 0) return null;
    }
    if (!opts.always && target === at - 1) return null;
    const row = path[target];
    return buildReplyTo({ id: row.id, threadId, role: 'user', text: rowText(row) });
}

/**
 * The quote a routine's result carries in the conversation it is posted to:
 * the message that asked for the routine (stamped on the job when `alma cron
 * add` created it), if that message is in this conversation. A check-in is
 * Alma texting first and quotes nothing.
 */
export function routineReplyTo(
    payload: { personalCheckIn?: boolean; replyTo?: ChatMessageReplyTo } | undefined,
    threadId: string | null | undefined
): ChatMessageReplyTo | undefined {
    const r = payload?.replyTo;
    if (payload?.personalCheckIn || !r || !threadId || r.threadId !== threadId) return undefined;
    return r;
}

/** A row the reader never sees: a marked repeat, a "(no output)" notice, the compaction rows. */
function isUnseenReply(row: PathRow): boolean {
    const meta = (row.metadata ?? {}) as Record<string, unknown>;
    if (meta.isCompactionIndicator || meta.isCompactionSummary) return true;
    return isHiddenDuplicateReply(row.message, meta) || isNoOutputNotice(row.message, meta);
}

/**
 * The earlier reply that the reply `messageId` repeats, or null — the case of
 * Alma saying the same thing twice in a row (user report: "two bubbles that
 * say the same thing"). It repeats one when:
 *
 *   • the user said nothing in between (only turns the system wrote in their
 *     place — the keep-your-promise nudge — or rows nobody sees), and
 *   • the two are close in time, and
 *   • it mostly restates the earlier text (isNearDuplicateReply), or it is
 *     the nudged turn's "(no output)": it had nothing new to say.
 *
 * Pure, like pickReplyTarget: the server hands in the active path.
 */
export function repeatedReply(path: readonly PathRow[], messageId: string): string | null {
    const at = path.findIndex(r => r.id === messageId);
    if (at < 0 || path[at].message?.role !== 'assistant') return null;
    const text = rowText(path[at]);
    if (!text) return null;
    let nudged = false;
    for (let i = at - 1; i >= 0; i--) {
        const row = path[i];
        if (isUserRequest(row)) return null;
        if (row.message?.role === 'user') {
            nudged ||= !!((row.metadata ?? {}) as Record<string, unknown>).personalNudge;
            continue;
        }
        if (row.message?.role !== 'assistant' || isUnseenReply(row)) continue;
        const earlier = rowText(row);
        if (!earlier) continue; // tools only: nothing on screen to repeat
        const t0 = Date.parse(row.createdAt ?? '');
        const t1 = Date.parse(path[at].createdAt ?? '');
        if (Number.isFinite(t0) && Number.isFinite(t1) && t1 - t0 > DUPLICATE_REPLY_WINDOW_MS) return null;
        if (nudged && isNoOutputSentinel(text)) return row.id;
        return isNearDuplicateReply(earlier, text) ? row.id : null;
    }
    return null;
}
