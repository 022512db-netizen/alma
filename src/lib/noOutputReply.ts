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
    return NO_OUTPUT_BARE.test(t) || NO_OUTPUT_TAIL.test(t) || NO_OUTPUT_BRACKET_STRAY.test(t);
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

function textOf(parts: unknown): string {
    return (Array.isArray(parts) ? parts : [])
        .filter((p): p is { type: 'text'; text: string } => (p as { type?: string })?.type === 'text' && typeof (p as { text?: unknown }).text === 'string')
        .map(p => p.text)
        .join('\n')
        .trim();
}
