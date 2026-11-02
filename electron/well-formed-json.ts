/**
 * JSON for clients that refuse a lone surrogate. `JSON.stringify` writes half
 * of an emoji that some `slice()` cut in two as a bare `\ud83d`, which is
 * valid JSON, but Apple's JSONSerialization rejects the whole document over
 * it, so the phone showed a chat as "Couldn't load: Bad thread payload".
 * Such strings come out with the stray half as U+FFFD instead.
 */
export function wellFormedJsonStringify(value: unknown): string | undefined {
    const text = JSON.stringify(value);
    // A well-formed string never stringifies to a surrogate escape, so the
    // slow pass runs only when one is there (or a literal backslash-u in text).
    if (text === undefined || !/\\u[dD][89a-fA-F]/.test(text)) return text;
    return JSON.stringify(value, (_key, v) => (typeof v === 'string' && !v.isWellFormed() ? v.toWellFormed() : v));
}
