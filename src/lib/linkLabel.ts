/**
 * Human-facing labels for http(s) links in chat markdown.
 *
 * The assistant is asked to write `[short title](url)`, but bare URLs still show
 * up — autolinked by remark-gfm, pasted verbatim, or copied from tool output. A
 * raw `https://huggingface.co/Qwen/Qwen3-Coder-480B-A35B-Instruct?tab=readme` is
 * noise inside a sentence; the reader wants "what site, roughly which page".
 */

const MAX_LABEL_LENGTH = 48;
const MAX_TAIL_LENGTH = 28;

/** The hostname a link belongs to (no `www.`), or null for anything that isn't http(s). */
export function linkHost(href: string | undefined | null): string | null {
    if (!href) return null;
    try {
        const url = new URL(href);
        if (url.protocol !== 'http:' && url.protocol !== 'https:') return null;
        return url.hostname.replace(/^www\./, '') || null;
    } catch {
        return null;
    }
}

function decodeSegment(segment: string): string {
    try {
        return decodeURIComponent(segment);
    } catch {
        return segment;
    }
}

/**
 * True when the link's visible text is just its own URL — i.e. the markdown had no
 * descriptive label, so we may substitute one. Tolerates the usual copy variants
 * (missing scheme, `www.`, trailing slash, percent-encoding).
 */
export function isBareUrlText(text: string, href: string): boolean {
    const norm = (s: string) =>
        decodeSegment(s.trim())
            .replace(/^https?:\/\//i, '')
            .replace(/^www\./i, '')
            .replace(/\/+$/, '')
            .toLowerCase();
    const t = norm(text);
    if (!t) return false;
    return t === norm(href);
}

/**
 * A short readable label for a bare URL: `host/path`, with the middle of a long path
 * folded into `…` so the last segment (usually the page's own name) survives.
 * Query strings and fragments are dropped — they rarely mean anything to a reader.
 */
export function describeUrl(href: string): string {
    let url: URL;
    try {
        url = new URL(href);
    } catch {
        return href;
    }
    const host = url.hostname.replace(/^www\./, '');
    const segments = url.pathname
        .split('/')
        .filter(Boolean)
        .map(decodeSegment)
        .filter(s => !/^index\.[a-z]+$/i.test(s));
    if (segments.length === 0) return host;

    const full = `${host}/${segments.join('/')}`;
    if (full.length <= MAX_LABEL_LENGTH) return full;

    let tail = segments[segments.length - 1];
    if (tail.length > MAX_TAIL_LENGTH) tail = `${tail.slice(0, MAX_TAIL_LENGTH - 1)}…`;
    if (segments.length === 1) return `${host}/${tail}`;

    // Keep the first segment when it's the "owner" (github.com/owner/…/repo reads better
    // than github.com/…/repo) and there is room for it.
    const head = segments[0];
    const withHead = `${host}/${head}/…/${tail}`;
    if (segments.length > 2 && withHead.length <= MAX_LABEL_LENGTH) return withHead;
    if (segments.length === 2) return `${host}/${head}/${tail}`.length <= MAX_LABEL_LENGTH ? `${host}/${head}/${tail}` : `${host}/…/${tail}`;
    return `${host}/…/${tail}`;
}
