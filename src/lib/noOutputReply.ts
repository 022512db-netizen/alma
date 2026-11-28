/**
 * One rule, shared by the server (what a background run may post) and the
 * clients (what they render), for a reply that says "I have nothing to say".
 */

/**
 * The "(no output)" sentinel a background run replies with when it has
 * nothing to say — in whatever words the model put it. Models translate it
 * into the conversation's language and its punctuation ("（无输出）"), quote
 * it, or bold it; an exact `=== '(no output)'` let all of those through as
 * a chat bubble that said only "（无输出）".
 */
const NO_OUTPUT_WORDS = '(?:no output|nothing to report|无输出|無輸出|没有输出|沒有輸出|无内容|出力なし)';
const NO_OUTPUT_BARE = new RegExp(`^[\\s"'\`*_“”「」『』]*${NO_OUTPUT_WORDS}[\\s"'\`*_“”「」『』。.]*$`, 'iu');
// Ending in the bracketed sentinel is the model's verdict of silence, even
// after a stray line of narration ("我先清理空间，再让它继续干活。 (no output)").
const NO_OUTPUT_TAIL = new RegExp(`[(（]\\s*${NO_OUTPUT_WORDS}\\s*[)）][\\s"'\`*_“”「」『』。.]*$`, 'iu');
// A reply that is nothing but the bracketed sentinel with a stray token the
// model let slip inside it ("(no output京)", "(no output dying)"): still
// silence. Only when the bracket is the whole reply, so a real reply ending
// in "(no output from the linter)" is never taken for one.
const NO_OUTPUT_BRACKET_STRAY = new RegExp(`^[\\s"'\`*_“”「」『』]*[(（]\\s*${NO_OUTPUT_WORDS}[^()（）\\n]{0,16}[)）][\\s"'\`*_“”「」『』。.]*$`, 'iu');

export function isNoOutputSentinel(text: string): boolean {
    const t = text.trim();
    if (!t) return false;
    return isWholeNoOutputSentinel(t) || NO_OUTPUT_TAIL.test(t);
}

/**
 * The reply is the sentinel and nothing else: bare, bracketed, decorated,
 * or bracketed with a stray token inside. Narration before it does not
 * count here: a reply a turn streamed into a conversation that merely ends
 * in "(no output)" ("ran it twice, the second time (no output)") is still
 * something the user reads.
 */
export function isWholeNoOutputSentinel(text: string): boolean {
    const t = text.trim();
    if (!t) return false;
    return NO_OUTPUT_BARE.test(t) || NO_OUTPUT_BRACKET_STRAY.test(t);
}

const NO_OUTPUT_WORD_LIST = ['no output', 'nothing to report', '无输出', '無輸出', '没有输出', '沒有輸出', '无内容', '出力なし'];
const NO_OUTPUT_LEAD = /^[\s"'`*_“”「」『』]*/u;
const NO_OUTPUT_TRAIL = /^[\s"'`*_“”「」『』。.]*$/u;
const NO_OUTPUT_STRAY_REST = /^[^()（）\n]{0,16}(?:[)）][\s"'`*_“”「」『』。.]*)?$/u;

/**
 * Text streamed so far that may still turn out to be the whole sentinel:
 * "（", "(no out", "（无输出）". A row holds such a reply back until it
 * either becomes something else or ends as the sentinel, so a "（无输出）"
 * bubble never flashes up and then vanishes. Empty text is not held: a
 * reply that has written nothing yet shows its thinking as usual.
 */
export function couldBecomeNoOutputSentinel(text: string): boolean {
    if (!text.trim()) return false;
    let t = text.replace(NO_OUTPUT_LEAD, '');
    const bracketed = /^[(（]/u.test(t);
    if (bracketed) t = t.slice(1).replace(/^\s+/u, '');
    const lower = t.toLowerCase();
    if (!lower) return true;
    for (const w of NO_OUTPUT_WORD_LIST) {
        if (w.startsWith(lower)) return true;
        if (!lower.startsWith(w)) continue;
        const rest = lower.slice(w.length);
        if (bracketed ? NO_OUTPUT_STRAY_REST.test(rest) : NO_OUTPUT_TRAIL.test(rest)) return true;
    }
    return false;
}

/**
 * A message the personal agent / a routine posted into a conversation
 * (metadata.personal) that says nothing but the no-output sentinel: the
 * "（无输出）" bubbles posted before the sentinel was matched in every
 * wording. Only whole-text notices with nothing else in them qualify.
 */
export function isNoOutputNotice(
    message: { role?: unknown; parts?: unknown } | null | undefined,
    metadata: Record<string, unknown> | null | undefined
): boolean {
    if (!message || message.role !== 'assistant' || !metadata?.personal) return false;
    const parts = Array.isArray(message.parts) ? message.parts : [];
    if (!parts.length || parts.some(p => (p as { type?: unknown })?.type !== 'text')) return false;
    return isNoOutputSentinel(textOf(message.parts));
}

/** Parts that put nothing in front of the reader besides the reply's words. */
const SILENT_PART_TYPES = new Set(['text', 'step-start', 'reasoning']);

/**
 * An assistant reply that says nothing but the no-output sentinel, in any
 * conversation: a posted notice (isNoOutputNotice), or a turn the model
 * itself answered with just "（无输出）" (it does, after a system note such
 * as a background task finishing). Shown as nothing; the message stays in
 * the thread. A reply with a tool call, a file, an image or handed-over
 * resources is never silent, nor one with any other words.
 *
 * `streaming`: the reply is still being written. Then it is held back while
 * its text may still become the sentinel (couldBecomeNoOutputSentinel), so
 * it is never drawn and then taken away; the final verdict is made on the
 * finished reply.
 */
export function isSilentReply(
    message: { role?: unknown; parts?: unknown } | null | undefined,
    metadata: Record<string, unknown> | null | undefined,
    opts?: { streaming?: boolean }
): boolean {
    if (!message || message.role !== 'assistant') return false;
    if (isNoOutputNotice(message, metadata)) return true;
    const parts = Array.isArray(message.parts) ? message.parts : [];
    if (!parts.length || parts.some(p => !SILENT_PART_TYPES.has(String((p as { type?: unknown })?.type)))) return false;
    const resources = metadata?.endResources;
    if (Array.isArray(resources) && resources.length) return false;
    const text = textOf(parts);
    if (!text) return false;
    return opts?.streaming ? couldBecomeNoOutputSentinel(text) : isWholeNoOutputSentinel(text);
}

function textOf(parts: unknown): string {
    return (Array.isArray(parts) ? parts : [])
        .filter((p): p is { type: 'text'; text: string } => (p as { type?: string })?.type === 'text' && typeof (p as { text?: unknown }).text === 'string')
        .map(p => p.text)
        .join('\n')
        .trim();
}
