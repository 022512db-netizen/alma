/**
 * Markers Alma splices into tool output for the MODEL, never for the reader:
 *
 *   • `...[alma compacted N chars — INCOMPLETE MODEL-VISIBLE OUTPUT; … Full
 *     output saved to /…/tool-overflow/….log. For full coverage, Read …]...`
 *     (electron/tools/toolResultCleaner.ts — a large result cut to fit the
 *     context, with the path the model reads the rest from);
 *   • `[TRUNCATED for storage: N → M chars; full output saved to …]`
 *     (electron/server.ts storageTruncationSuffix — the stored copy capped).
 *
 * The model needs them verbatim, so the stored text keeps them. A person
 * reading a tool card sees an engine talking to itself (user report: "this
 * doesn't read like a person, it reads like a machine debugging"), so the
 * clients drop them at render time and leave a quiet "…" where text was cut.
 * iOS mirrors this in ios-native/Alma/Chat/ToolOutputMarkers.swift.
 */

/** The cleaner's form: dots, the bracket, dots, on a line of its own. The path may hold `]`, so match to the closing `]...` first. */
const COMPACTED_DOTTED = /\n?\.{3}\[alma compacted\b[^\n]*?\]\.{3}\n?/g;
/** Any other `[alma compacted …]` (older/shorter forms, or the dots trimmed away). */
const COMPACTED_BARE = /\.{0,3}\[alma compacted\b[^\]\n]*\]\.{0,3}/g;
/** The storage cap's suffix: always the tail of the value, one line. */
const STORAGE_TRUNCATED = /\n*\[TRUNCATED for storage:[^\n]*\]/g;

const ELLIPSIS = '…';

/** Whether `text` holds a model-only marker (cheap pre-check). */
export function hasModelMarkers(text: string): boolean {
    return text.includes('[alma compacted') || text.includes('[TRUNCATED for storage:');
}

/** `text` with the model-only markers replaced by a plain "…" where content was cut. */
export function stripModelMarkers(text: string): string {
    if (!hasModelMarkers(text)) return text;
    return text.replace(COMPACTED_DOTTED, `\n${ELLIPSIS}\n`).replace(COMPACTED_BARE, ELLIPSIS).replace(STORAGE_TRUNCATED, `\n${ELLIPSIS}`);
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
    if (typeof value !== 'object' || value === null || Array.isArray(value)) return false;
    const proto = Object.getPrototypeOf(value);
    return proto === Object.prototype || proto === null;
}

/**
 * A tool output (string, or any JSON shape: Bash's {stdout, stderr}, Read's
 * {content}, …) with every string's markers stripped. Returns the SAME
 * reference when nothing changed, so memoized renderers don't re-run.
 */
export function stripToolOutputMarkers<T>(output: T): T {
    if (typeof output === 'string') return stripModelMarkers(output) as T;
    if (Array.isArray(output)) {
        let changed = false;
        const next = output.map(item => {
            const cleaned = stripToolOutputMarkers(item);
            if (cleaned !== item) changed = true;
            return cleaned;
        });
        return (changed ? next : output) as T;
    }
    if (isPlainObject(output)) {
        let next: Record<string, unknown> | null = null;
        for (const [key, value] of Object.entries(output)) {
            const cleaned = stripToolOutputMarkers(value);
            if (cleaned !== value) {
                next ??= { ...output };
                next[key] = cleaned;
            }
        }
        return (next ?? output) as T;
    }
    return output;
}
