/**
 * Hashline edit mode — a line-addressable edit format using content hashes.
 *
 * Each line in a file is identified by its 1-indexed line number and a short
 * hash derived from the normalized line text.
 * The combined `LINE#ID` reference acts as both an address and a staleness check:
 * if the file has changed since the caller last read it, hash mismatches are caught
 * before any mutation occurs.
 *
 * Ported from oh-my-pi (can1357/oh-my-pi) hashline implementation.
 * Adapted for Node.js/Electron (no Bun dependency).
 */

import * as crypto from 'node:crypto';

// ═══════════════════════════════════════════════════════════════════════════
// Hash computation
// ═══════════════════════════════════════════════════════════════════════════

const NIBBLE_STR = 'ZPMQVRWSNKTXJBYH';

const DICT = Array.from({ length: 256 }, (_, i) => {
    const h = i >>> 4;
    const l = i & 0x0f;
    return `${NIBBLE_STR[h]}${NIBBLE_STR[l]}`;
});

const RE_SIGNIFICANT = /[\p{L}\p{N}]/u;

/**
 * Simple hash function (Node.js compatible replacement for Bun.hash.xxHash32).
 * Uses MD5 truncated to 1 byte for speed — we only need 256 buckets.
 */
function quickHash(input: string, seed: number): number {
    const hash = crypto.createHash('md5');
    hash.update(`${seed}:${input}`);
    const buf = hash.digest();
    return buf[0];
}

/**
 * Compute a short hash tag for a single line.
 * For lines with no alphanumeric characters, mixes in the line number to reduce collisions.
 */
export function computeLineHash(idx: number, line: string): string {
    if (line.endsWith('\r')) {
        line = line.slice(0, -1);
    }
    line = line.replace(/\s+/g, '');

    let seed = 0;
    if (!RE_SIGNIFICANT.test(line)) {
        seed = idx;
    }
    return DICT[quickHash(line, seed) & 0xff];
}

/**
 * Format a line tag: `LINE#HASH`
 */
export function formatLineTag(line: number, text: string): string {
    return `${line}#${computeLineHash(line, text)}`;
}

/**
 * Format file text with hashline prefixes for display.
 * Each line becomes `LINENUM#HASH:TEXT` where LINENUM is 1-indexed.
 */
export function formatHashLines(text: string, startLine = 1): string {
    const lines = text.split('\n');
    return lines
        .map((line, i) => {
            const num = startLine + i;
            return `${formatLineTag(num, line)}:${line}`;
        })
        .join('\n');
}

// ═══════════════════════════════════════════════════════════════════════════
// Types
// ═══════════════════════════════════════════════════════════════════════════

export type Anchor = { line: number; hash: string };

export type HashlineEdit =
    | { op: 'replace'; pos: Anchor; end?: Anchor; lines: string[] }
    | { op: 'append'; pos?: Anchor; lines: string[] }
    | { op: 'prepend'; pos?: Anchor; lines: string[] };

interface HashMismatch {
    line: number;
    expected: string;
    actual: string;
}

// ═══════════════════════════════════════════════════════════════════════════
// Tag parsing
// ═══════════════════════════════════════════════════════════════════════════

/**
 * Parse a line reference string like `"5#ZP"` into structured form.
 */
export function parseTag(ref: string): Anchor {
    const match = ref.match(/^\s*[>+-]*\s*(\d+)\s*#\s*([ZPMQVRWSNKTXJBYH]{2})/);
    if (!match) {
        throw new Error(`Invalid line reference "${ref}". Expected format "LINE#ID" (e.g. "5#ZP").`);
    }
    const line = parseInt(match[1], 10);
    if (line < 1) {
        throw new Error(`Line number must be >= 1, got ${line} in "${ref}".`);
    }
    return { line, hash: match[2] };
}

// ═══════════════════════════════════════════════════════════════════════════
// Mismatch error
// ═══════════════════════════════════════════════════════════════════════════

const MISMATCH_CONTEXT = 2;

export class HashlineMismatchError extends Error {
    readonly remaps: ReadonlyMap<string, string>;
    constructor(
        public readonly mismatches: HashMismatch[],
        public readonly fileLines: string[]
    ) {
        super(HashlineMismatchError.formatMessage(mismatches, fileLines));
        this.name = 'HashlineMismatchError';
        const remaps = new Map<string, string>();
        for (const m of mismatches) {
            const actual = computeLineHash(m.line, fileLines[m.line - 1]);
            remaps.set(`${m.line}#${m.expected}`, `${m.line}#${actual}`);
        }
        this.remaps = remaps;
    }

    static formatMessage(mismatches: HashMismatch[], fileLines: string[]): string {
        const mismatchSet = new Map<number, HashMismatch>();
        for (const m of mismatches) {
            mismatchSet.set(m.line, m);
        }

        const displayLines = new Set<number>();
        for (const m of mismatches) {
            const lo = Math.max(1, m.line - MISMATCH_CONTEXT);
            const hi = Math.min(fileLines.length, m.line + MISMATCH_CONTEXT);
            for (let i = lo; i <= hi; i++) {
                displayLines.add(i);
            }
        }

        const sorted = [...displayLines].sort((a, b) => a - b);
        const lines: string[] = [];
        lines.push(
            `${mismatches.length} line${mismatches.length > 1 ? 's have' : ' has'} changed since last read. Use the updated LINE#ID references shown below (>>> marks changed lines).`
        );
        lines.push('');

        let prevLine = -1;
        for (const lineNum of sorted) {
            if (prevLine !== -1 && lineNum > prevLine + 1) {
                lines.push('    ...');
            }
            prevLine = lineNum;

            const text = fileLines[lineNum - 1];
            const hash = computeLineHash(lineNum, text);
            const prefix = `${lineNum}#${hash}`;

            if (mismatchSet.has(lineNum)) {
                lines.push(`>>> ${prefix}:${text}`);
            } else {
                lines.push(`    ${prefix}:${text}`);
            }
        }
        return lines.join('\n');
    }
}

// ═══════════════════════════════════════════════════════════════════════════
// Edit application
// ═══════════════════════════════════════════════════════════════════════════

const MIN_AUTOCORRECT_LENGTH = 2;

function shouldAutocorrect(line: string, otherLine: string): boolean {
    if (!line || line !== otherLine) return false;
    line = line.trim();
    if (line.length < MIN_AUTOCORRECT_LENGTH) {
        return line.endsWith('}') || line.endsWith(')');
    }
    return true;
}

/**
 * Apply an array of hashline edits to file content.
 *
 * Each edit operation identifies target lines by LINE#HASH reference.
 * Edits are sorted bottom-up (highest line first) so earlier splices
 * don't invalidate later line numbers.
 *
 * @returns The modified content and the 1-indexed first changed line number
 */
export function applyHashlineEdits(
    text: string,
    edits: HashlineEdit[]
): {
    lines: string;
    firstChangedLine: number | undefined;
    warnings?: string[];
    noopEdits?: Array<{ editIndex: number; loc: string; current: string }>;
} {
    if (edits.length === 0) {
        return { lines: text, firstChangedLine: undefined };
    }

    const fileLines = text.split('\n');
    const originalFileLines = [...fileLines];
    let firstChangedLine: number | undefined;
    const noopEdits: Array<{ editIndex: number; loc: string; current: string }> = [];
    const warnings: string[] = [];

    // Pre-validate: collect all hash mismatches before mutating
    const mismatches: HashMismatch[] = [];
    function validateRef(ref: Anchor): boolean {
        if (ref.line < 1 || ref.line > fileLines.length) {
            throw new Error(`Line ${ref.line} does not exist (file has ${fileLines.length} lines)`);
        }
        const actualHash = computeLineHash(ref.line, fileLines[ref.line - 1]);
        if (actualHash === ref.hash) {
            return true;
        }
        mismatches.push({ line: ref.line, expected: ref.hash, actual: actualHash });
        return false;
    }

    for (const edit of edits) {
        switch (edit.op) {
            case 'replace': {
                if (edit.end) {
                    const startValid = validateRef(edit.pos);
                    const endValid = validateRef(edit.end);
                    if (!startValid || !endValid) continue;
                    if (edit.pos.line > edit.end.line) {
                        throw new Error(`Range start line ${edit.pos.line} must be <= end line ${edit.end.line}`);
                    }
                } else {
                    if (!validateRef(edit.pos)) continue;
                }
                break;
            }
            case 'append': {
                if (edit.pos && !validateRef(edit.pos)) continue;
                if (edit.lines.length === 0) {
                    edit.lines = [''];
                }
                break;
            }
            case 'prepend': {
                if (edit.pos && !validateRef(edit.pos)) continue;
                if (edit.lines.length === 0) {
                    edit.lines = [''];
                }
                break;
            }
        }
    }

    if (mismatches.length > 0) {
        throw new HashlineMismatchError(mismatches, fileLines);
    }

    // Auto-correct escaped tab indentation
    for (const edit of edits) {
        if (edit.lines.length === 0) continue;
        const hasEscapedTabs = edit.lines.some(line => line.includes('\\t'));
        if (!hasEscapedTabs) continue;
        const hasRealTabs = edit.lines.some(line => line.includes('\t'));
        if (hasRealTabs) continue;
        let correctedCount = 0;
        const corrected = edit.lines.map(line =>
            line.replace(/^((?:\\t)+)/, escaped => {
                correctedCount += escaped.length / 2;
                return '\t'.repeat(escaped.length / 2);
            })
        );
        if (correctedCount === 0) continue;
        edit.lines = corrected;
        warnings.push('Auto-corrected escaped tab indentation: converted leading \\t to real tab characters');
    }

    // Deduplicate identical edits
    const seenEditKeys = new Map<string, number>();
    const dedupIndices = new Set<number>();
    for (let i = 0; i < edits.length; i++) {
        const edit = edits[i];
        let lineKey: string;
        switch (edit.op) {
            case 'replace':
                lineKey = edit.end ? `r:${edit.pos.line}:${edit.end.line}` : `s:${edit.pos.line}`;
                break;
            case 'append':
                lineKey = edit.pos ? `i:${edit.pos.line}` : 'ieof';
                break;
            case 'prepend':
                lineKey = edit.pos ? `ib:${edit.pos.line}` : 'ibef';
                break;
        }
        const dstKey = `${lineKey}:${edit.lines.join('\n')}`;
        if (seenEditKeys.has(dstKey)) {
            dedupIndices.add(i);
        } else {
            seenEditKeys.set(dstKey, i);
        }
    }
    if (dedupIndices.size > 0) {
        for (let i = edits.length - 1; i >= 0; i--) {
            if (dedupIndices.has(i)) edits.splice(i, 1);
        }
    }

    // Sort bottom-up
    const annotated = edits.map((edit, idx) => {
        let sortLine: number;
        let precedence: number;
        switch (edit.op) {
            case 'replace':
                sortLine = edit.end ? edit.end.line : edit.pos.line;
                precedence = 0;
                break;
            case 'append':
                sortLine = edit.pos ? edit.pos.line : fileLines.length + 1;
                precedence = 1;
                break;
            case 'prepend':
                sortLine = edit.pos ? edit.pos.line : 0;
                precedence = 2;
                break;
        }
        return { edit, idx, sortLine, precedence };
    });
    annotated.sort((a, b) => b.sortLine - a.sortLine || a.precedence - b.precedence || a.idx - b.idx);

    // Apply edits bottom-up
    for (const { edit, idx } of annotated) {
        switch (edit.op) {
            case 'replace': {
                if (!edit.end) {
                    // Single line replace
                    const origLines = originalFileLines.slice(edit.pos.line - 1, edit.pos.line);
                    if (origLines.every((line, i) => line === edit.lines[i]) && origLines.length === edit.lines.length) {
                        noopEdits.push({
                            editIndex: idx,
                            loc: `${edit.pos.line}#${edit.pos.hash}`,
                            current: origLines.join('\n'),
                        });
                        break;
                    }
                    fileLines.splice(edit.pos.line - 1, 1, ...edit.lines);
                    trackFirstChanged(edit.pos.line);
                } else {
                    // Range replace
                    const count = edit.end.line - edit.pos.line + 1;
                    const newLines = [...edit.lines];

                    // Auto-correct: trailing replacement line duplicating next surviving line
                    const trailingReplacementLine = newLines[newLines.length - 1]?.trimEnd();
                    const nextSurvivingLine = fileLines[edit.end.line]?.trimEnd();
                    if (shouldAutocorrect(trailingReplacementLine, nextSurvivingLine) && fileLines[edit.end.line - 1]?.trimEnd() !== trailingReplacementLine) {
                        newLines.pop();
                        warnings.push(`Auto-corrected range replace: removed trailing line "${trailingReplacementLine}" that duplicated next surviving line`);
                    }

                    // Auto-correct: leading replacement line duplicating previous surviving line
                    const leadingReplacementLine = newLines[0]?.trimEnd();
                    const prevSurvivingLine = fileLines[edit.pos.line - 2]?.trimEnd();
                    if (shouldAutocorrect(leadingReplacementLine, prevSurvivingLine) && fileLines[edit.pos.line - 1]?.trimEnd() !== leadingReplacementLine) {
                        newLines.shift();
                        warnings.push(
                            `Auto-corrected range replace: removed leading line "${leadingReplacementLine}" that duplicated preceding surviving line`
                        );
                    }

                    fileLines.splice(edit.pos.line - 1, count, ...newLines);
                    trackFirstChanged(edit.pos.line);
                }
                break;
            }
            case 'append': {
                if (edit.lines.length === 0) {
                    noopEdits.push({
                        editIndex: idx,
                        loc: edit.pos ? `${edit.pos.line}#${edit.pos.hash}` : 'EOF',
                        current: edit.pos ? originalFileLines[edit.pos.line - 1] : '',
                    });
                    break;
                }
                if (edit.pos) {
                    fileLines.splice(edit.pos.line, 0, ...edit.lines);
                    trackFirstChanged(edit.pos.line + 1);
                } else {
                    if (fileLines.length === 1 && fileLines[0] === '') {
                        fileLines.splice(0, 1, ...edit.lines);
                        trackFirstChanged(1);
                    } else {
                        fileLines.splice(fileLines.length, 0, ...edit.lines);
                        trackFirstChanged(fileLines.length - edit.lines.length + 1);
                    }
                }
                break;
            }
            case 'prepend': {
                if (edit.lines.length === 0) {
                    noopEdits.push({
                        editIndex: idx,
                        loc: edit.pos ? `${edit.pos.line}#${edit.pos.hash}` : 'BOF',
                        current: edit.pos ? originalFileLines[edit.pos.line - 1] : '',
                    });
                    break;
                }
                if (edit.pos) {
                    fileLines.splice(edit.pos.line - 1, 0, ...edit.lines);
                    trackFirstChanged(edit.pos.line);
                } else {
                    if (fileLines.length === 1 && fileLines[0] === '') {
                        fileLines.splice(0, 1, ...edit.lines);
                    } else {
                        fileLines.splice(0, 0, ...edit.lines);
                    }
                    trackFirstChanged(1);
                }
                break;
            }
        }
    }

    return {
        lines: fileLines.join('\n'),
        firstChangedLine,
        ...(warnings.length > 0 ? { warnings } : {}),
        ...(noopEdits.length > 0 ? { noopEdits } : {}),
    };

    function trackFirstChanged(line: number): void {
        if (firstChangedLine === undefined || line < firstChangedLine) {
            firstChangedLine = line;
        }
    }
}
