// Shared by the channel bridges that stream an early acknowledgment and then
// send the final reply, which must not repeat what already went out.

/** Whitespace-free form, for comparing texts that differ only in joiners. */
export function squashWhitespace(s: string): string {
    return s.replace(/\s+/g, '');
}

/**
 * Drop `sent` from the start of `text`, ignoring whitespace differences: the
 * streamed early acknowledgment concatenates text parts directly while the
 * stored message joins them with newlines, so an exact `startsWith` missed and
 * the whole reply went out a second time.
 */
export function stripSentPrefix(text: string, sent: string): string {
    const want = squashWhitespace(sent);
    if (!want) return text.trim();
    let matched = 0;
    let i = 0;
    for (; i < text.length && matched < want.length; i++) {
        if (/\s/.test(text[i])) continue;
        if (text[i] !== want[matched]) return text.trim();
        matched++;
    }
    return matched === want.length ? text.slice(i).trim() : text.trim();
}
