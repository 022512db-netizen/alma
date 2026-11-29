/**
 * Live translation: how a reply is cut into blocks.
 *
 * This is the reference for the three ports (desktop-native
 * internal/livetr, iOS LiveTranslate.swift, Android LiveTranslate.kt). They
 * must cut the same text into the same blocks, because the server caches a
 * translation by the block's text: a block the desktop paid for is free on
 * the phone only if the phone asks for exactly the same string. The golden
 * cases in src/lib/__fixtures__/live-translate-chunks.json hold every port to
 * this file.
 *
 * Rules:
 * - Fenced code (``` or ~~~, up to 3 spaces of indent) is never a block and
 *   never sent. Tables, rules (---) and HTML-only lines are not sent either.
 * - Blank lines end a block. A heading is a block of its own; each list item
 *   starts a block (its wrapped lines stay with it); a run of quote lines is
 *   one block.
 * - While the reply is still streaming, the last block is finished only when
 *   something follows it (a blank line, a fence, another block). Half a
 *   sentence is never sent.
 * - A block is worth translating only when it reads as prose in a Latin
 *   script: after inline code, links' targets, URLs and paths are taken out,
 *   at least 3 Latin letters remain and they outnumber CJK characters; error
 *   and stack lines (`Error: …`, `at foo (…)`) are left alone.
 */

export interface LiveBlock {
    /** The block's markdown, trimmed: the cache key and what is sent. */
    text: string;
    /** First and last line (0-based, inclusive) in the source. */
    start: number;
    end: number;
    /** Whether the block is finished (always true once the reply is). */
    done: boolean;
    /** Whether the block should be translated at all. */
    translate: boolean;
}

const FENCE = /^ {0,3}(`{3,}|~{3,})/;
const HEADING = /^ {0,3}#{1,6}(\s|$)/;
const LIST_ITEM = /^\s*([-*+]|\d{1,9}[.)])\s+\S/;
const QUOTE = /^ {0,3}>/;
const TABLE = /^\s*\|/;
const RULE = /^ {0,3}([-*_])(\s*\1){2,}\s*$/;
const HTML_ONLY = /^\s*<\/?[A-Za-z][^>]*>\s*$/;
const ERROR_LINE =
    /^\s*(?:(?:error|fatal|panic|warning|exception)(?:\[[^\]]*\])?:|Traceback \(most recent call last\)|[A-Za-z_.]*(?:Error|Exception):|at\s+\S+\s+\(.*:\d+(?::\d+)?\)\s*$)/i;

type Kind = 'para' | 'heading' | 'item' | 'quote' | 'skip';

function kindOf(line: string): Kind {
    if (HEADING.test(line)) return 'heading';
    if (RULE.test(line) || TABLE.test(line) || HTML_ONLY.test(line)) return 'skip';
    if (LIST_ITEM.test(line)) return 'item';
    if (QUOTE.test(line)) return 'quote';
    return 'para';
}

/** Prose test: see the header. Exported for the ports' tests. */
/** A letter of the scripts live translation reads: Latin (with accents), CJK, kana, Hangul. */
function isLetter(c: number): boolean {
    return (
        (c >= 65 && c <= 90) ||
        (c >= 97 && c <= 122) ||
        (c >= 0xc0 && c <= 0x24f && c !== 0xd7 && c !== 0xf7) ||
        (c >= 0x3040 && c <= 0x30ff) ||
        (c >= 0x3400 && c <= 0x9fff) ||
        (c >= 0xac00 && c <= 0xd7af) ||
        (c >= 0xf900 && c <= 0xfaff)
    );
}

/**
 * Is a block prose worth asking the server about: not code, a path or an
 * error, and three letters or more of any script. Which language it is in,
 * and whether it needs translating at all, the server decides
 * (electron/live-translate.ts detectLiveLang).
 */
export function worthTranslating(text: string): boolean {
    const lines = text.split('\n');
    if (lines.every(l => ERROR_LINE.test(l))) return false;
    const prose = text
        .replace(/`+[^`]*`+/g, ' ')
        .replace(/\]\([^)]*\)/g, ']')
        .replace(/https?:\/\/\S+/g, ' ')
        .replace(/(?:^|\s)(?:~|\.{1,2})?\/[^\s]*/g, ' ')
        .replace(/[A-Za-z0-9_.-]+\.[A-Za-z]{1,5}(?::\d+)?\b/g, ' ');
    let letters = 0;
    for (const ch of prose) if (isLetter(ch.codePointAt(0)!)) letters++;
    return letters >= 3;
}

/** Cut `source` into blocks. `streaming`: the reply is still being written. */
export function liveBlocks(source: string, streaming: boolean): LiveBlock[] {
    const lines = source.split('\n');
    const out: LiveBlock[] = [];
    let cur: { kind: Kind; start: number; end: number } | null = null;
    let fence: { ch: string; len: number } | null = null;

    const close = (followed: boolean) => {
        if (!cur) return;
        const text = lines
            .slice(cur.start, cur.end + 1)
            .join('\n')
            .trim();
        if (text && cur.kind !== 'skip') {
            out.push({ text, start: cur.start, end: cur.end, done: followed, translate: worthTranslating(text) });
        }
        cur = null;
    };

    for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        if (fence) {
            const m = line.match(FENCE);
            if (m && m[1][0] === fence.ch && m[1].length >= fence.len && line.trim() === m[1]) fence = null;
            continue;
        }
        const fm = line.match(FENCE);
        if (fm) {
            close(true);
            fence = { ch: fm[1][0], len: fm[1].length };
            continue;
        }
        if (!line.trim()) {
            close(true);
            continue;
        }
        const k = kindOf(line);
        if (cur) {
            const c: { kind: Kind; start: number; end: number } = cur;
            const joins =
                k === 'para' ? c.kind !== 'heading' && c.kind !== 'skip' : k === 'quote' ? c.kind === 'quote' : k === 'skip' ? c.kind === 'skip' : false;
            if (joins) {
                c.end = i;
                continue;
            }
            close(true);
        }
        cur = { kind: k, start: i, end: i };
    }
    // The last block: finished when the reply is, or when a line ended after it
    // and the next one cannot continue it (a heading is one line).
    if (cur) {
        const c: { kind: Kind; start: number; end: number } = cur;
        const endedLine = c.end < lines.length - 1;
        close(!streaming || (endedLine && c.kind === 'heading'));
    }
    return out;
}
