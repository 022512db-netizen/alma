/**
 * The identifier checklist of a compaction request (postmortem/357).
 *
 * A summarizer compressing hundreds of messages drops the one-line mentions:
 * the worktree named once an hour ago, the pane still running, the build
 * waiting on Apple. A rule in the prompt ("keep every identifier") barely
 * moves that — the model has to find them first. So the code finds them: every
 * `code span` and bare URL of the transcript that looks like a handle (a path,
 * an id, a version, a branch-like name, a hash), once, with the line of its
 * latest mention, oldest first. The list goes after the transcript in an
 * <identifiers> block; the model decides which belong to open work (Chain of
 * Density's missing-entity step, done by code instead of a second call).
 *
 * server-go/internal/compaction/identifiers.go is the Go port; both run
 * server-go/internal/compaction/testdata/identifier_cases.json. Whitespace is
 * ASCII and lengths are code points, so the two ports agree byte for byte.
 */

/** At most this many identifiers (the latest mentions win). */
export const MAX_IDENTIFIERS = 200;
/** A mention line longer than this many code points is cut, with "…". */
const MAX_LINE = 160;

const SPAN = /`([^`\n]+)`/g;
/** A code span longer than this many code points is prose or code, not a handle. */
const MAX_SPAN = 200;
const URL = /https?:\/\/[^ \t\r\n\f\v`'"<>)\]）」]+/g;
const ASCII_SPACE = /[ \t\r\n\f\v]/;
const URL_TAIL = /[.,;:。，；：]+$/;

function trimSpaces(s: string): string {
    return s.replace(/^[ \t\r\f\v]+/, '').replace(/[ \t\r\f\v]+$/, '');
}

/** A `code span` or URL that names something: not prose, not a keyword. */
export function looksLikeHandle(v: string): boolean {
    const n = Array.from(v).length;
    if (n < 2 || n > MAX_SPAN || ASCII_SPACE.test(v)) return false;
    if (/^[0-9a-f]{7,40}$/.test(v) && /[0-9]/.test(v)) return true; // a commit hash
    return /[/:]/.test(v) || /[0-9]{3,}/.test(v) || /^[A-Za-z0-9]+(?:[-_.][A-Za-z0-9]+)+$/.test(v);
}

export interface Identifier {
    value: string;
    line: string;
}

/** The handles of `text`, each once at its latest mention, oldest first, the latest `max`. */
export function extractIdentifiers(text: string, max = MAX_IDENTIFIERS): Identifier[] {
    const seen = new Map<string, Identifier>();
    for (const raw of text.split('\n')) {
        const line = trimSpaces(raw);
        if (!line) continue;
        const values = [
            ...Array.from(line.matchAll(SPAN), m => trimSpaces(m[1])),
            ...Array.from(line.matchAll(URL), m => m[0].replace(URL_TAIL, '')),
        ];
        for (const value of values) {
            if (!looksLikeHandle(value)) continue;
            const cps = Array.from(line);
            seen.delete(value);
            seen.set(value, { value, line: cps.length > MAX_LINE ? `${cps.slice(0, MAX_LINE - 1).join('')}…` : line });
        }
    }
    const all = Array.from(seen.values());
    return all.slice(Math.max(0, all.length - max));
}

/** The <identifiers> block appended to a summarization request, or '' when there are none. */
export function identifierChecklist(formattedMessages: string): string {
    const ids = extractIdentifiers(formattedMessages);
    if (!ids.length) return '';
    return `\n\n<identifiers>\n${ids.map(i => `- \`${i.value}\` — ${i.line}`).join('\n')}\n</identifiers>`;
}
