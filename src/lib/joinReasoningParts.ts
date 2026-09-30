/**
 * Joins the texts of consecutive reasoning parts into one thinking body.
 *
 * Real multi-part reasoning (OpenAI summary parts) is whole paragraphs that
 * each need a blank line between them. But some OpenAI-compatible proxies open
 * a fresh reasoning block for every streamed token, and a blanket '\n\n' join
 * then renders the thought one word per line. A short, single-line fragment on
 * either side of a seam is a token split, so it is glued back verbatim; a part
 * that opens with a markdown heading or bold title is always a new paragraph.
 */
const FRAGMENT_MAX_CHARS = 32;

const isFragment = (text: string) => text.length <= FRAGMENT_MAX_CHARS && !text.includes('\n');
const opensParagraph = (text: string) => /^\s*(\*\*|#)/.test(text);

export function joinReasoningParts(texts: readonly string[]): string {
    let out = '';
    let prev: string | undefined;
    for (const text of texts) {
        if (!text) continue;
        if (prev === undefined) {
            out = text;
        } else if (out.endsWith('\n') || text.startsWith('\n')) {
            out += text;
        } else if (!opensParagraph(text) && (isFragment(prev) || isFragment(text))) {
            out += text;
        } else {
            out += `\n\n${text}`;
        }
        prev = text;
    }
    return out;
}
