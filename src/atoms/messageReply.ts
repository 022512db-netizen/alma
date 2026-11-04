import { atom } from 'jotai';
import type { ChatMessageReplyTo } from '@/types/chat';

/**
 * The message the composer is replying to, per thread. Set by a message's
 * "Reply" menu item (ChatMessageCard), shown above the composer and sent as
 * `userMessageMetadata.replyTo` by Chat.tsx, which clears it after sending.
 */
export const pendingReplyAtom = atom<Record<string, ChatMessageReplyTo>>({});

/**
 * One-shot "scroll to the quoted message and flash it" request from a reply's
 * quote block, consumed by Chat.tsx (same handshake as crewJumpAtom). The
 * token lets the same quote be clicked twice.
 */
export interface ReplyJumpTarget {
    token: number;
    threadId: string;
    messageId: string;
}

export const replyJumpAtom = atom<ReplyJumpTarget | null>(null);

/**
 * Ids of the messages each open chat currently lists, by thread (published by
 * Chat.tsx; split panes can show several threads at once). A quote whose
 * original is not here (compacted away, trimmed, deleted, on another branch)
 * renders without the jump affordance.
 */
export const listedMessageIdsAtom = atom<Record<string, ReadonlySet<string>>>({});
