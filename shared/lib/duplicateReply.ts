/**
 * One rule, shared by the server (which marks a reply as a repeat) and the
 * clients (which render nothing for it), for "Alma said the same thing twice".
 *
 * The case it exists for: Alma answers in the personal main chat, the
 * keep-your-promise nudge fires ("your last message said you would do
 * something"), and the nudged turn restates the answer it just gave. Two
 * near-identical bubbles land seconds apart and read like a bot, not a person.
 * iOS mirrors `isNearDuplicateReply` in ios-native/Alma/Chat/MessageRow.swift.
 */

/** Below this many characters (after normalizing) a reply is too short to call a repeat: "好的" twice is fine. */
const MIN_CHARS = 12;
/** Share of the newer reply's character bigrams already present in the earlier one. */
const OVERLAP = 0.7;
/** Repeats further apart than this are a new answer, not a double send. */
export const DUPLICATE_REPLY_WINDOW_MS = 10 * 60_000;

/** Lowercased, letters/digits/CJK only: whitespace, punctuation, markdown and emoji don't count. */
function normalize(text: string): string {
    return text.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '');
}

function bigrams(s: string): Map<string, number> {
    const out = new Map<string, number>();
    const chars = Array.from(s);
    for (let i = 0; i < chars.length - 1; i++) {
        const g = chars[i] + chars[i + 1];
        out.set(g, (out.get(g) ?? 0) + 1);
    }
    return out;
}

/**
 * Whether `later` mostly repeats `earlier`: at least 70% of its character
 * bigrams (counted with multiplicity) already appear in `earlier`, and it adds
 * little length of its own. A reply that quotes the earlier one and then says
 * something new is not a repeat.
 */
export function isNearDuplicateReply(earlier: string | null | undefined, later: string | null | undefined): boolean {
    const a = normalize(earlier ?? '');
    const b = normalize(later ?? '');
    if (Array.from(a).length < MIN_CHARS || Array.from(b).length < MIN_CHARS) return false;
    if (a === b) return true;
    const ga = bigrams(a);
    const gb = bigrams(b);
    let total = 0;
    let shared = 0;
    for (const [g, n] of gb) {
        total += n;
        shared += Math.min(n, ga.get(g) ?? 0);
    }
    if (!total || shared / total < OVERLAP) return false;
    // New material beyond what was already said: a long tail of it is a real follow-up.
    return total - shared <= Math.max(20, total * 0.3);
}

/** Text of a stored message's text parts, joined. */
export function messageTextOf(parts: unknown): string {
    return (Array.isArray(parts) ? parts : [])
        .filter((p): p is { type: 'text'; text: string } => (p as { type?: string })?.type === 'text' && typeof (p as { text?: unknown }).text === 'string')
        .map(p => p.text)
        .join('\n')
        .trim();
}

/**
 * A reply the server marked as a repeat of the one before it (metadata
 * `personalDuplicateOf`): the clients render nothing for it. The row stays in
 * the thread (and in the model's context), only unseen.
 */
export function isHiddenDuplicateReply(message: { role?: unknown } | null | undefined, metadata: Record<string, unknown> | null | undefined): boolean {
    return !!message && message.role === 'assistant' && typeof metadata?.personalDuplicateOf === 'string' && metadata.personalDuplicateOf.length > 0;
}
