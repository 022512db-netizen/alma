// Emoji reactions on chat messages, stored in ChatMessageMetadata.reactions.
// Pure helpers so the server route, the renderer's optimistic overlay and the
// tests all apply the exact same rules.

import type { MessageReaction } from '../../electron/database-schema';

export type ReactionOp = 'add' | 'remove';

/** Distinct emoji one message may carry. */
export const MAX_REACTIONS_PER_MESSAGE = 12;
/** An emoji with skin tone + ZWJ sequence stays well under this. */
const MAX_EMOJI_LENGTH = 32;

/** A non-empty, short string with at least one pictographic code point. */
export function isValidReactionEmoji(value: unknown): value is string {
    if (typeof value !== 'string') return false;
    const emoji = value.trim();
    if (!emoji || emoji !== value || emoji.length > MAX_EMOJI_LENGTH) return false;
    if (/\s/.test(emoji)) return false;
    return /\p{Extended_Pictographic}|\p{Regional_Indicator}/u.test(emoji);
}

export function normalizeReactions(value: unknown): MessageReaction[] {
    if (!Array.isArray(value)) return [];
    const seen = new Set<string>();
    const out: MessageReaction[] = [];
    for (const item of value) {
        const emoji = (item as { emoji?: unknown })?.emoji;
        if (!isValidReactionEmoji(emoji) || seen.has(emoji)) continue;
        seen.add(emoji);
        const reactedAt = (item as { reactedAt?: unknown }).reactedAt;
        out.push({ emoji, reactedAt: typeof reactedAt === 'string' ? reactedAt : '' });
    }
    return out;
}

/**
 * Apply one add/remove. Idempotent: adding a present emoji or removing an
 * absent one returns the list unchanged (same contents), so a retried request
 * never flips the state back. Returns null when an add would exceed the cap.
 */
export function applyReactionOp(current: unknown, emoji: string, op: ReactionOp, now: string = new Date().toISOString()): MessageReaction[] | null {
    const list = normalizeReactions(current);
    const has = list.some(r => r.emoji === emoji);
    if (op === 'remove') return has ? list.filter(r => r.emoji !== emoji) : list;
    if (has) return list;
    if (list.length >= MAX_REACTIONS_PER_MESSAGE) return null;
    return [...list, { emoji, reactedAt: now }];
}
