/**
 * Outbound Markdown -> Telegram Bot API 10.1 InputRichMessage converter.
 *
 * Converts Markdown (tables, headings, fenced code blocks, ordered/unordered/task
 * lists, blockquotes, horizontal dividers, display math, and inline formatting)
 * into explicit Bot API 10.1 InputRichBlock / RichText payloads suitable for
 * `sendRichMessage`.
 *
 * Bot API 10.1 limits (https://core.telegram.org/bots/api#rich-messages):
 *   - Up to 32768 UTF-8 characters in rich message text
 *   - Up to 500 blocks (including nested blocks, list items, table rows, quotes, details)
 *   - Up to 16 levels of nested formatting and blocks
 *   - Up to 20 columns in a table
 *
 * Go's twin: server-go/internal/telegrambridge/richmessage.go.
 */

export const MAX_RICH_MESSAGE_CHARS = 32000;
export const MAX_RICH_MESSAGE_BLOCKS = 450;
export const MAX_RICH_TABLE_COLS = 20;
const MAX_RICH_BLOCK_DEPTH = 6;
const MAX_RICH_INLINE_DEPTH = 8;

export type RichText =
    | string
    | RichText[]
    | { type: 'bold'; text: RichText }
    | { type: 'italic'; text: RichText }
    | { type: 'underline'; text: RichText }
    | { type: 'strikethrough'; text: RichText }
    | { type: 'spoiler'; text: RichText }
    | { type: 'marked'; text: RichText }
    | { type: 'code'; text: RichText }
    | { type: 'url'; text: RichText; url: string }
    | { type: 'email_address'; text: RichText; email_address: string }
    | { type: 'phone_number'; text: RichText; phone_number: string }
    | { type: 'mathematical_expression'; expression: string };

export type TableAlign = 'left' | 'center' | 'right';
export type TableValign = 'top' | 'middle' | 'bottom';

export interface RichBlockTableCell {
    text: RichText;
    is_header?: true;
    colspan?: number;
    rowspan?: number;
    align: TableAlign;
    valign: TableValign;
}

export interface InputRichBlockListItem {
    blocks: InputRichBlock[];
    has_checkbox?: true;
    is_checked?: true;
    value?: number;
    type?: '1' | 'a' | 'A' | 'i' | 'I';
}

export type InputRichBlock =
    | { type: 'paragraph'; text: RichText }
    | { type: 'heading'; text: RichText; size: number }
    | { type: 'pre'; text: RichText; language?: string }
    | { type: 'footer'; text: RichText }
    | { type: 'divider' }
    | { type: 'mathematical_expression'; expression: string }
    | { type: 'list'; items: InputRichBlockListItem[] }
    | { type: 'blockquote'; blocks: InputRichBlock[]; credit?: RichText }
    | { type: 'expandable_blockquote'; blocks: InputRichBlock[]; credit?: RichText }
    | { type: 'table'; cells: RichBlockTableCell[][]; is_bordered?: true; is_striped?: true; is_compact?: true; caption?: RichText }
    | { type: 'details'; summary: RichText; blocks: InputRichBlock[]; is_open?: true };

export interface InputRichMessage {
    blocks: InputRichBlock[];
    is_rtl?: boolean;
    skip_entity_detection?: boolean;
}

const TABLE_CELL_BR_RE = /<br\s*\/?>/gi;
const WORD_CHAR_RE = /^[\p{L}\p{N}]$/u;

/**
 * Returns true if `text` contains any Markdown formatting (table, heading,
 * fenced code block, list, blockquote, divider, display math, or inline
 * bold/italic/strikethrough/code/link/spoiler/marked) that should be sent via
 * Telegram Bot API 10.1 `sendRichMessage`.
 * Plain text (even multi-line or multi-paragraph with no Markdown formatting)
 * returns false so it continues using lightweight `sendMessage`.
 */
export function shouldSendAsRichMessage(text: string): boolean {
    const blocks = parseMarkdownBlocks(text);
    return blocksHaveRichFormatting(blocks);
}

function blocksHaveRichFormatting(blocks: InputRichBlock[]): boolean {
    if (blocks.length === 0) return false;
    for (const b of blocks) {
        if (b.type !== 'paragraph') return true;
        if (typeof b.text !== 'string') return true;
    }
    return false;
}

/**
 * Converts Markdown text into a single Bot API 10.1 `InputRichMessage`, or null
 * when `text` has no content. Use `markdownToRichMessages` when large content
 * may need to be split across multiple messages.
 */
export function markdownToRichMessage(text: string): InputRichMessage | null {
    const msgs = markdownToRichMessages(text);
    return msgs.length > 0 ? msgs[0] : null;
}

/**
 * Converts Markdown text into one or more Bot API 10.1 `InputRichMessage`
 * objects, splitting safely when content exceeds Telegram's 32768-character
 * or 500-block limits.
 */
export function markdownToRichMessages(text: string): InputRichMessage[] {
    const blocks = parseMarkdownBlocks(text);
    if (blocks.length === 0) return [];
    return splitRichBlocks(blocks);
}

function normalizeNewlines(s: string): string {
    return s.replace(/\r\n/g, '\n').replace(/\r/g, '\n');
}

function parseMarkdownBlocks(text: string): InputRichBlock[] {
    const norm = normalizeNewlines(text);
    if (norm.trim() === '') return [];
    return parseMarkdownLines(norm.split('\n'), 0);
}

function parseMarkdownLines(lines: string[], depth: number): InputRichBlock[] {
    const blocks: InputRichBlock[] = [];
    const n = lines.length;
    let i = 0;

    while (i < n) {
        if (lines[i].trim() === '') {
            i++;
            continue;
        }

        // 1. Fenced code block (``` or ~~~), including ```math.
        const fence = parseFenceOpen(lines[i]);
        if (fence) {
            const bodyStart = i + 1;
            let j = bodyStart;
            while (j < n && !isFenceClose(lines[j], fence.char, fence.len)) {
                j++;
            }
            const body = lines.slice(bodyStart, j).join('\n');
            i = j < n ? j + 1 : n;
            if (fence.lang.toLowerCase() === 'math') {
                const expr = body.trim();
                if (expr !== '') {
                    blocks.push({ type: 'mathematical_expression', expression: expr });
                }
            } else if (body !== '') {
                const block: InputRichBlock = fence.lang ? { type: 'pre', text: body, language: fence.lang } : { type: 'pre', text: body };
                blocks.push(block);
            }
            continue;
        }

        // 2. Display math block ($$...$$ single-line or multi-line).
        const math = parseMathBlock(lines, i);
        if (math) {
            if (math.expr !== '') {
                blocks.push({ type: 'mathematical_expression', expression: math.expr });
            }
            i = math.nextIdx;
            continue;
        }

        // 3. Horizontal rule / divider (---, ***, ___).
        if (isHorizontalRule(lines[i])) {
            blocks.push({ type: 'divider' });
            i++;
            continue;
        }

        // 4. ATX heading (#..######).
        const heading = parseATXHeading(lines[i]);
        if (heading) {
            if (heading.text !== '') {
                blocks.push({ type: 'heading', text: parseInline(heading.text, 0), size: heading.level });
            }
            i++;
            continue;
        }

        // 5. GFM Markdown table (header + alignment separator + body rows).
        const tbl = parseTableBlock(lines, i);
        if (tbl) {
            if (tbl.block) blocks.push(tbl.block);
            i = tbl.nextIdx;
            continue;
        }

        // 6. Blockquote (> ...).
        if (isBlockquoteStart(lines[i])) {
            const inner: string[] = [];
            while (i < n) {
                const stripped = stripBlockquotePrefix(lines[i]);
                if (stripped === null) break;
                inner.push(stripped);
                i++;
            }
            let sub: InputRichBlock[] = [];
            if (depth < MAX_RICH_BLOCK_DEPTH) {
                sub = parseMarkdownLines(inner, depth + 1);
            } else {
                const joined = inner.join('\n').trim();
                if (joined !== '') {
                    sub = [{ type: 'paragraph', text: parseInline(joined, 0) }];
                }
            }
            if (sub.length > 0) {
                blocks.push({ type: 'blockquote', blocks: sub });
            }
            continue;
        }

        // 7. List (unordered, ordered, task lists, with nested sub-lists).
        if (parseListMarker(lines[i])) {
            const res = parseListBlock(lines, i, depth);
            if (res.block) blocks.push(res.block);
            i = res.nextIdx;
            continue;
        }

        // 8. Paragraph: collect consecutive lines until blank line or another block start.
        const paraLines: string[] = [lines[i]];
        i++;
        while (i < n && lines[i].trim() !== '') {
            if (startsBlockAt(lines, i)) break;
            paraLines.push(lines[i]);
            i++;
        }
        const paraText = paraLines.join('\n');
        if (paraText.trim() !== '') {
            blocks.push({ type: 'paragraph', text: parseInline(paraText, 0) });
        }
    }

    return blocks;
}

function startsBlockAt(lines: string[], i: number): boolean {
    const line = lines[i];
    if (parseFenceOpen(line)) return true;
    if (parseMathBlock(lines, i)) return true;
    if (isHorizontalRule(line)) return true;
    if (parseATXHeading(line)) return true;
    if (isTableStart(lines, i)) return true;
    if (isBlockquoteStart(line)) return true;
    if (parseListMarker(line)) return true;
    return false;
}

function leadingSpaces(line: string): number {
    let n = 0;
    while (n < line.length && line[n] === ' ') n++;
    return n;
}

function parseFenceOpen(line: string): { char: string; len: number; lang: string } | null {
    const indent = leadingSpaces(line);
    if (indent > 3 || indent >= line.length) return null;
    const ch = line[indent];
    if (ch !== '`' && ch !== '~') return null;
    let j = indent;
    while (j < line.length && line[j] === ch) j++;
    const count = j - indent;
    if (count < 3) return null;
    const info = line.slice(j).trim();
    if (ch === '`' && info.includes('`')) return null;
    const lang = info ? info.split(/\s+/)[0] : '';
    return { char: ch, len: count, lang };
}

function isFenceClose(line: string, fenceChar: string, fenceLen: number): boolean {
    const indent = leadingSpaces(line);
    if (indent > 3 || indent >= line.length || line[indent] !== fenceChar) return false;
    let j = indent;
    while (j < line.length && line[j] === fenceChar) j++;
    if (j - indent < fenceLen) return false;
    return line.slice(j).trim() === '';
}

function parseMathBlock(lines: string[], i: number): { expr: string; nextIdx: number } | null {
    const trimmed = lines[i].trim();
    if (!trimmed.startsWith('$$')) return null;
    // Single-line $$expr$$
    if (trimmed.length > 4 && trimmed.endsWith('$$')) {
        const inner = trimmed.slice(2, -2).trim();
        if (inner !== '') return { expr: inner, nextIdx: i + 1 };
        return null;
    }
    // Multi-line $$\n...\n$$
    if (trimmed === '$$') {
        for (let j = i + 1; j < lines.length; j++) {
            if (lines[j].trim() === '$$') {
                const inner = lines.slice(i + 1, j).join('\n').trim();
                return { expr: inner, nextIdx: j + 1 };
            }
        }
    }
    return null;
}

function isHorizontalRule(line: string): boolean {
    const indent = leadingSpaces(line);
    if (indent > 3 || indent >= line.length) return false;
    const ch = line[indent];
    if (ch !== '-' && ch !== '*' && ch !== '_') return false;
    let count = 0;
    for (let k = indent; k < line.length; k++) {
        const c = line[k];
        if (c === ch) count++;
        else if (c !== ' ' && c !== '\t') return false;
    }
    return count >= 3;
}

function parseATXHeading(line: string): { level: number; text: string } | null {
    const indent = leadingSpaces(line);
    if (indent > 3 || indent >= line.length || line[indent] !== '#') return null;
    let j = indent;
    while (j < line.length && line[j] === '#') j++;
    const lvl = j - indent;
    if (lvl < 1 || lvl > 6) return null;
    if (j < line.length && line[j] !== ' ' && line[j] !== '\t') return null;
    let rest = line.slice(j).trim();
    // Strip optional closing #'s preceded by space (CommonMark ATX heading).
    if (rest !== '') {
        let end = rest.length;
        while (end > 0 && rest[end - 1] === '#') end--;
        if (end === 0) {
            rest = '';
        } else if (end < rest.length && (rest[end - 1] === ' ' || rest[end - 1] === '\t')) {
            rest = rest.slice(0, end).trim();
        }
    }
    return { level: lvl, text: rest };
}

function isBlockquoteStart(line: string): boolean {
    const indent = leadingSpaces(line);
    if (indent > 3 || indent >= line.length || line[indent] !== '>') return false;
    // Require space/tab after '>' so emoticons (>_<, >:)) and comparisons (>= 5) stay plain text.
    if (indent + 1 >= line.length) return false;
    return line[indent + 1] === ' ' || line[indent + 1] === '\t';
}

function stripBlockquotePrefix(line: string): string | null {
    const indent = leadingSpaces(line);
    if (indent > 3 || indent >= line.length || line[indent] !== '>') return null;
    if (indent + 1 === line.length) return '';
    if (line[indent + 1] === ' ' || line[indent + 1] === '\t') {
        return line.slice(indent + 2);
    }
    return null;
}

// --- Markdown Tables ---

function splitTableRow(line: string): string[] {
    let s = line.trim();
    if (s.startsWith('|')) s = s.slice(1);
    // Strip trailing unescaped '|'.
    if (s.endsWith('|')) {
        let bs = 0;
        for (let k = s.length - 2; k >= 0 && s[k] === '\\'; k--) bs++;
        if (bs % 2 === 0) s = s.slice(0, -1);
    }

    const cells: string[] = [];
    let cur = '';
    let inCode = 0;
    for (let i = 0; i < s.length; ) {
        const ch = s[i];
        if (ch === '\\' && inCode === 0 && i + 1 < s.length && s[i + 1] === '|') {
            cur += '|';
            i += 2;
            continue;
        }
        if (ch === '`') {
            let j = i;
            while (j < s.length && s[j] === '`') j++;
            const run = j - i;
            if (inCode === 0) inCode = run;
            else if (inCode === run) inCode = 0;
            cur += s.slice(i, j);
            i = j;
            continue;
        }
        if (ch === '|' && inCode === 0) {
            cells.push(cur.trim());
            cur = '';
            i++;
            continue;
        }
        cur += ch;
        i++;
    }
    cells.push(cur.trim());
    return cells;
}

function parseTableAlignments(line: string): TableAlign[] | null {
    const trimmed = line.trim();
    if (trimmed === '' || !trimmed.includes('-')) return null;
    const raw = splitTableRow(trimmed);
    if (raw.length === 0) return null;
    const aligns: TableAlign[] = [];
    for (const cell of raw) {
        const c = cell.trim();
        if (c.length === 0) return null;
        const left = c[0] === ':';
        const right = c[c.length - 1] === ':';
        let inner = c;
        if (left) inner = inner.slice(1);
        if (right && inner.length > 0) inner = inner.slice(0, -1);
        if (inner.length === 0) return null;
        for (let k = 0; k < inner.length; k++) {
            if (inner[k] !== '-') return null;
        }
        if (left && right) aligns.push('center');
        else if (right) aligns.push('right');
        else aligns.push('left');
    }
    return aligns;
}

function isTableStart(lines: string[], i: number): boolean {
    if (i + 1 >= lines.length) return false;
    const headerLine = lines[i];
    const sepLine = lines[i + 1];
    if (!headerLine.includes('|')) return false;
    const aligns = parseTableAlignments(sepLine);
    if (!aligns) return false;
    const headerCells = splitTableRow(headerLine);
    if (headerCells.length !== aligns.length) return false;
    if (headerCells.length === 1 && !sepLine.includes('|')) return false;
    return true;
}

function parseTableBlock(lines: string[], i: number): { block: InputRichBlock | null; nextIdx: number } | null {
    if (!isTableStart(lines, i)) return null;
    const headerCells = splitTableRow(lines[i]);
    const aligns = parseTableAlignments(lines[i + 1])!;
    const colCount = headerCells.length;

    const rawLines = [lines[i], lines[i + 1]];
    const bodyRows: string[][] = [];
    let j = i + 2;
    while (j < lines.length) {
        const line = lines[j];
        if (line.trim() === '' || !line.includes('|')) break;
        if (parseFenceOpen(line)) break;
        if (parseATXHeading(line)) break;
        if (isBlockquoteStart(line)) break;
        rawLines.push(line);
        bodyRows.push(splitTableRow(line));
        j++;
    }

    // Telegram Bot API 10.1 allows up to 20 columns per table.
    // Preserve wider tables losslessly as a preformatted block.
    if (colCount > MAX_RICH_TABLE_COLS) {
        return { block: { type: 'pre', text: rawLines.join('\n') }, nextIdx: j };
    }

    const buildCell = (rawText: string, align: TableAlign, isHeader: boolean): RichBlockTableCell => {
        const clean = rawText.replace(TABLE_CELL_BR_RE, '\n');
        const text = parseInline(clean, 0);
        if (isHeader) {
            return { text, is_header: true, align, valign: 'top' };
        }
        return { text, align, valign: 'top' };
    };

    const rows: RichBlockTableCell[][] = [];
    rows.push(headerCells.map((hc, c) => buildCell(hc, aligns[c], true)));
    for (const br of bodyRows) {
        const row: RichBlockTableCell[] = [];
        for (let c = 0; c < colCount; c++) {
            row.push(buildCell(c < br.length ? br[c] : '', aligns[c], false));
        }
        rows.push(row);
    }

    return {
        block: { type: 'table', cells: rows, is_bordered: true, is_striped: true },
        nextIdx: j,
    };
}

// --- Lists ---

interface ListMarker {
    indent: number;
    contentIndent: number;
    ordered: boolean;
    value: number;
    hasCheckbox: boolean;
    isChecked: boolean;
    rest: string;
}

function parseListMarker(line: string): ListMarker | null {
    const indent = leadingSpaces(line);
    if (indent >= line.length) return null;
    const rest = line.slice(indent);
    let ordered = false;
    let value = 0;
    let contentIndent = indent;
    let body = '';

    if ((rest[0] === '-' || rest[0] === '*' || rest[0] === '+') && rest.length >= 2 && (rest[1] === ' ' || rest[1] === '\t')) {
        if (isHorizontalRule(line)) return null;
        let k = 1;
        while (k < rest.length && (rest[k] === ' ' || rest[k] === '\t')) k++;
        ordered = false;
        contentIndent = indent + k;
        body = rest.slice(k);
    } else if (rest[0] >= '0' && rest[0] <= '9') {
        let d = 0;
        while (d < rest.length && rest[d] >= '0' && rest[d] <= '9') d++;
        if (d === 0 || d > 9 || d + 1 >= rest.length || (rest[d] !== '.' && rest[d] !== ')') || (rest[d + 1] !== ' ' && rest[d + 1] !== '\t')) {
            return null;
        }
        value = parseInt(rest.slice(0, d), 10);
        if (Number.isNaN(value)) return null;
        let k = d + 1;
        while (k < rest.length && (rest[k] === ' ' || rest[k] === '\t')) k++;
        ordered = true;
        contentIndent = indent + k;
        body = rest.slice(k);
    } else {
        return null;
    }

    let hasCheckbox = false;
    let isChecked = false;
    if (body.length >= 3 && body[0] === '[' && body[2] === ']' && (body[1] === ' ' || body[1] === 'x' || body[1] === 'X')) {
        if (body.length === 3 || body[3] === ' ' || body[3] === '\t') {
            hasCheckbox = true;
            isChecked = body[1] === 'x' || body[1] === 'X';
            body = body.length > 3 ? body.slice(4).trim() : '';
        }
    }

    return { indent, contentIndent, ordered, value, hasCheckbox, isChecked, rest: body };
}

function parseListBlock(lines: string[], start: number, depth: number): { block: InputRichBlock | null; nextIdx: number } {
    const first = parseListMarker(lines[start]);
    if (!first) return { block: null, nextIdx: start };
    const baseIndent = first.indent;
    const ordered = first.ordered;
    const n = lines.length;
    let i = start;
    const items: InputRichBlockListItem[] = [];

    while (i < n) {
        const m = parseListMarker(lines[i]);
        if (!m || m.indent !== baseIndent || m.ordered !== ordered) break;
        i++;

        const subLines: string[] = [];
        while (i < n) {
            if (lines[i].trim() === '') {
                let k = i;
                while (k < n && lines[k].trim() === '') k++;
                if (k >= n) {
                    i = k;
                    break;
                }
                const nextM = parseListMarker(lines[k]);
                if (nextM && nextM.indent === baseIndent && nextM.ordered === ordered) {
                    i = k;
                    break;
                }
                if (leadingSpaces(lines[k]) > baseIndent) {
                    subLines.push('');
                    i++;
                    continue;
                }
                break;
            }
            if (leadingSpaces(lines[i]) > baseIndent) {
                subLines.push(lines[i]);
                i++;
                continue;
            }
            break;
        }

        const itemBlocks: InputRichBlock[] = [];
        if (m.rest.trim() !== '') {
            itemBlocks.push({ type: 'paragraph', text: parseInline(m.rest, 0) });
        }
        if (subLines.length > 0) {
            let minIndent = -1;
            for (const sl of subLines) {
                if (sl.trim() === '') continue;
                const sp = leadingSpaces(sl);
                if (minIndent < 0 || sp < minIndent) minIndent = sp;
            }
            if (minIndent > m.contentIndent) minIndent = m.contentIndent;
            if (minIndent < 0) minIndent = 0;
            const dedented = subLines.map(sl => (sl.length >= minIndent ? sl.slice(minIndent) : sl.replace(/^ +/, '')));
            if (depth < MAX_RICH_BLOCK_DEPTH) {
                itemBlocks.push(...parseMarkdownLines(dedented, depth + 1));
            } else {
                const joined = dedented.join('\n').trim();
                if (joined !== '') {
                    itemBlocks.push({ type: 'paragraph', text: parseInline(joined, 0) });
                }
            }
        }
        if (itemBlocks.length === 0) continue;

        const item: InputRichBlockListItem = { blocks: itemBlocks };
        if (m.hasCheckbox) {
            item.has_checkbox = true;
            if (m.isChecked) item.is_checked = true;
        }
        if (m.ordered) {
            item.value = m.value;
            item.type = '1';
        }
        items.push(item);
    }

    if (items.length === 0) return { block: null, nextIdx: i };
    return { block: { type: 'list', items }, nextIdx: i };
}

// --- Inline Markdown Parser ---

const ESCAPABLE_PUNCT = new Set(['\\', '`', '*', '_', '{', '}', '[', ']', '(', ')', '#', '+', '-', '.', '!', '~', '|', '=']);

function isSpaceChar(ch: string): boolean {
    return ch === ' ' || ch === '\t' || ch === '\n' || ch === '\r';
}

function isWordCharBefore(s: string, pos: number): boolean {
    if (pos <= 0) return false;
    let idx = pos - 1;
    const code = s.charCodeAt(idx);
    if (code >= 0xdc00 && code <= 0xdfff && idx > 0) {
        const hi = s.charCodeAt(idx - 1);
        if (hi >= 0xd800 && hi <= 0xdbff) idx--;
    }
    const cp = s.codePointAt(idx);
    return cp !== undefined && WORD_CHAR_RE.test(String.fromCodePoint(cp));
}

function isWordCharAt(s: string, pos: number): boolean {
    if (pos >= s.length) return false;
    const cp = s.codePointAt(pos);
    return cp !== undefined && WORD_CHAR_RE.test(String.fromCodePoint(cp));
}

function parseInline(s: string, depth: number): RichText {
    if (s === '' || depth >= MAX_RICH_INLINE_DEPTH) return s;

    const out: RichText[] = [];
    let plain = '';
    const flushPlain = () => {
        if (plain.length > 0) {
            out.push(plain);
            plain = '';
        }
    };

    const n = s.length;
    let i = 0;
    while (i < n) {
        const ch = s[i];

        // 1. Backslash escape.
        if (ch === '\\' && i + 1 < n && ESCAPABLE_PUNCT.has(s[i + 1])) {
            plain += s[i + 1];
            i += 2;
            continue;
        }

        // 2. Inline code span (`...` or ``...``).
        if (ch === '`') {
            let j = i;
            while (j < n && s[j] === '`') j++;
            const tickLen = j - i;
            const closePos = findMatchingBackticks(s, j, tickLen);
            if (closePos >= 0) {
                let inner = s.slice(j, closePos);
                if (tickLen >= 2 && inner.length >= 2 && inner[0] === ' ' && inner[inner.length - 1] === ' ' && inner.replace(/ /g, '') !== '') {
                    inner = inner.slice(1, -1);
                }
                if (inner !== '') {
                    flushPlain();
                    out.push({ type: 'code', text: inner });
                    i = closePos + tickLen;
                    continue;
                }
            }
            plain += s.slice(i, j);
            i = j;
            continue;
        }

        // 3. Link: [label](url).
        if (ch === '[') {
            const link = parseInlineLink(s, i, depth);
            if (link) {
                flushPlain();
                out.push(link.node);
                i = link.nextIdx;
                continue;
            }
        }

        // 4. Asterisk emphasis: ***, **, *.
        if (ch === '*') {
            let runEnd = i;
            while (runEnd < n && s[runEnd] === '*') runEnd++;
            const runLen = runEnd - i;
            if (runLen === 3) {
                const closePos = findDelimClose(s, i + 3, '*', 3, false);
                if (closePos > i + 3) {
                    flushPlain();
                    const inner = parseInline(s.slice(i + 3, closePos), depth + 1);
                    out.push({ type: 'bold', text: { type: 'italic', text: inner } });
                    i = closePos + 3;
                    continue;
                }
            }
            if (runLen === 2) {
                const closePos = findStarClose(s, i + 2, 2);
                if (closePos > i + 2) {
                    flushPlain();
                    out.push({ type: 'bold', text: parseInline(s.slice(i + 2, closePos), depth + 1) });
                    i = closePos + 2;
                    continue;
                }
            }
            if (runLen === 1) {
                const closePos = findStarClose(s, i + 1, 1);
                if (closePos > i + 1) {
                    flushPlain();
                    out.push({ type: 'italic', text: parseInline(s.slice(i + 1, closePos), depth + 1) });
                    i = closePos + 1;
                    continue;
                }
            }
            plain += s.slice(i, runEnd);
            i = runEnd;
            continue;
        }

        // 5. Underscore emphasis: __, _ (word-boundary guarded to protect snake_case).
        if (ch === '_') {
            let runEnd = i;
            while (runEnd < n && s[runEnd] === '_') runEnd++;
            const runLen = runEnd - i;
            if (!isWordCharBefore(s, i)) {
                if (runLen === 2) {
                    const closePos = findDelimClose(s, i + 2, '_', 2, true);
                    if (closePos > i + 2) {
                        flushPlain();
                        out.push({ type: 'bold', text: parseInline(s.slice(i + 2, closePos), depth + 1) });
                        i = closePos + 2;
                        continue;
                    }
                }
                if (runLen === 1) {
                    const closePos = findDelimClose(s, i + 1, '_', 1, true);
                    if (closePos > i + 1) {
                        flushPlain();
                        out.push({ type: 'italic', text: parseInline(s.slice(i + 1, closePos), depth + 1) });
                        i = closePos + 1;
                        continue;
                    }
                }
            }
            plain += s.slice(i, runEnd);
            i = runEnd;
            continue;
        }

        // 6. Strikethrough: ~~text~~.
        if (ch === '~' && i + 1 < n && s[i + 1] === '~' && (i + 2 >= n || s[i + 2] !== '~')) {
            const closePos = findDelimClose(s, i + 2, '~', 2, false);
            if (closePos > i + 2) {
                flushPlain();
                out.push({ type: 'strikethrough', text: parseInline(s.slice(i + 2, closePos), depth + 1) });
                i = closePos + 2;
                continue;
            }
        }

        // 7. Spoiler: ||text||.
        if (ch === '|' && i + 1 < n && s[i + 1] === '|' && (i + 2 >= n || s[i + 2] !== '|')) {
            const closePos = findDelimClose(s, i + 2, '|', 2, false);
            if (closePos > i + 2) {
                flushPlain();
                out.push({ type: 'spoiler', text: parseInline(s.slice(i + 2, closePos), depth + 1) });
                i = closePos + 2;
                continue;
            }
        }

        // 8. Marked/highlight: ==text==.
        if (ch === '=' && i + 1 < n && s[i + 1] === '=' && (i + 2 >= n || s[i + 2] !== '=')) {
            const closePos = findDelimClose(s, i + 2, '=', 2, false);
            if (closePos > i + 2) {
                flushPlain();
                out.push({ type: 'marked', text: parseInline(s.slice(i + 2, closePos), depth + 1) });
                i = closePos + 2;
                continue;
            }
        }

        plain += ch;
        i++;
    }
    flushPlain();

    if (out.length === 0) return '';
    if (out.length === 1) return out[0];
    return out;
}

function findMatchingBackticks(s: string, from: number, tickLen: number): number {
    const n = s.length;
    for (let i = from; i < n; ) {
        if (s[i] === '`') {
            let j = i;
            while (j < n && s[j] === '`') j++;
            if (j - i === tickLen) return i;
            i = j;
            continue;
        }
        i++;
    }
    return -1;
}

function skipCodeSpanAt(s: string, pos: number): number {
    const n = s.length;
    let j = pos;
    while (j < n && s[j] === '`') j++;
    const tickLen = j - pos;
    const closePos = findMatchingBackticks(s, j, tickLen);
    return closePos >= 0 ? closePos + tickLen : j;
}

function findStarClose(s: string, start: number, need: number): number {
    const n = s.length;
    if (start >= n || isSpaceChar(s[start])) return -1;
    for (let i = start; i < n; ) {
        const ch = s[i];
        if (ch === '\\' && i + 1 < n) {
            i += 2;
            continue;
        }
        if (ch === '`') {
            i = skipCodeSpanAt(s, i);
            continue;
        }
        if (ch === '*') {
            let j = i;
            while (j < n && s[j] === '*') j++;
            const runLen = j - i;
            if (i > start && !isSpaceChar(s[i - 1])) {
                if (runLen === need) return i;
                if (runLen === 3) return j - need;
            }
            i = j;
            continue;
        }
        i++;
    }
    return -1;
}

function findDelimClose(s: string, start: number, delim: string, need: number, wordBoundary: boolean): number {
    const n = s.length;
    if (start >= n || isSpaceChar(s[start])) return -1;
    for (let i = start; i < n; ) {
        const ch = s[i];
        if (ch === '\\' && i + 1 < n) {
            i += 2;
            continue;
        }
        if (ch === '`') {
            i = skipCodeSpanAt(s, i);
            continue;
        }
        if (ch === delim) {
            let j = i;
            while (j < n && s[j] === delim) j++;
            const runLen = j - i;
            if (runLen === need && i > start && !isSpaceChar(s[i - 1])) {
                if (!wordBoundary || !isWordCharAt(s, j)) return i;
            }
            i = j;
            continue;
        }
        i++;
    }
    return -1;
}

function parseInlineLink(s: string, start: number, depth: number): { node: RichText; nextIdx: number } | null {
    const n = s.length;
    if (start >= n || s[start] !== '[') return null;
    let bracketDepth = 0;
    let labelEnd = -1;
    for (let i = start; i < n; ) {
        const ch = s[i];
        if (ch === '\\' && i + 1 < n) {
            i += 2;
            continue;
        }
        if (ch === '`') {
            i = skipCodeSpanAt(s, i);
            continue;
        }
        if (ch === '[') bracketDepth++;
        else if (ch === ']') {
            bracketDepth--;
            if (bracketDepth === 0) {
                labelEnd = i;
                break;
            }
        }
        i++;
    }
    if (labelEnd < 0 || labelEnd + 1 >= n || s[labelEnd + 1] !== '(') return null;

    let parenDepth = 0;
    let destEnd = -1;
    for (let i = labelEnd + 1; i < n; ) {
        const ch = s[i];
        if (ch === '\\' && i + 1 < n) {
            i += 2;
            continue;
        }
        if (ch === '\n') break;
        if (ch === '(') parenDepth++;
        else if (ch === ')') {
            parenDepth--;
            if (parenDepth === 0) {
                destEnd = i;
                break;
            }
        }
        i++;
    }
    if (destEnd < 0) return null;

    const label = s.slice(start + 1, labelEnd);
    const rawDest = s.slice(labelEnd + 2, destEnd).trim();
    if (rawDest === '') return null;

    let dest = rawDest;
    if (dest.startsWith('<')) {
        const endAngle = dest.indexOf('>');
        if (endAngle > 1) dest = dest.slice(1, endAngle).trim();
    } else {
        const sp = dest.search(/[ \t]/);
        if (sp > 0) dest = dest.slice(0, sp);
    }

    const lower = dest.toLowerCase();
    if (lower.startsWith('https://') || lower.startsWith('http://') || lower.startsWith('tg://')) {
        const textVal: RichText = label.trim() !== '' ? parseInline(label, depth + 1) : dest;
        return { node: { type: 'url', text: textVal, url: dest }, nextIdx: destEnd + 1 };
    }
    if (lower.startsWith('mailto:') && dest.length > 'mailto:'.length) {
        const addr = dest.slice('mailto:'.length);
        const textVal: RichText = label.trim() !== '' ? parseInline(label, depth + 1) : addr;
        return { node: { type: 'email_address', text: textVal, email_address: addr }, nextIdx: destEnd + 1 };
    }
    if (lower.startsWith('tel:') && dest.length > 'tel:'.length) {
        const phone = dest.slice('tel:'.length);
        const textVal: RichText = label.trim() !== '' ? parseInline(label, depth + 1) : phone;
        return { node: { type: 'phone_number', text: textVal, phone_number: phone }, nextIdx: destEnd + 1 };
    }
    return null;
}

// --- Limits & Splitting ---

function runeCount(s: string): number {
    let count = 0;
    for (let i = 0; i < s.length; i++) {
        const code = s.charCodeAt(i);
        if (code >= 0xd800 && code <= 0xdbff && i + 1 < s.length) {
            const lo = s.charCodeAt(i + 1);
            if (lo >= 0xdc00 && lo <= 0xdfff) i++;
        }
        count++;
    }
    return count;
}

function richTextRuneCount(v: RichText | undefined): number {
    if (v === undefined) return 0;
    if (typeof v === 'string') return runeCount(v);
    if (Array.isArray(v)) {
        let total = 0;
        for (const item of v) total += richTextRuneCount(item);
        return total;
    }
    if (v.type === 'mathematical_expression') return runeCount(v.expression);
    return richTextRuneCount(v.text);
}

function richBlockMetrics(b: InputRichBlock): { blocks: number; chars: number } {
    switch (b.type) {
        case 'paragraph':
        case 'heading':
        case 'pre':
        case 'footer':
            return { blocks: 1, chars: richTextRuneCount(b.text) };
        case 'divider':
            return { blocks: 1, chars: 0 };
        case 'mathematical_expression':
            return { blocks: 1, chars: runeCount(b.expression) };
        case 'table': {
            let chars = richTextRuneCount(b.caption);
            for (const row of b.cells) {
                for (const cell of row) chars += richTextRuneCount(cell.text);
            }
            return { blocks: 1 + b.cells.length, chars };
        }
        case 'list': {
            let blocks = 1;
            let chars = 0;
            for (const it of b.items) {
                blocks++; // list item itself counts toward the 500-block limit
                for (const sb of it.blocks) {
                    const m = richBlockMetrics(sb);
                    blocks += m.blocks;
                    chars += m.chars;
                }
            }
            return { blocks, chars };
        }
        case 'blockquote':
        case 'expandable_blockquote': {
            let blocks = 1;
            let chars = richTextRuneCount(b.credit);
            for (const sb of b.blocks) {
                const m = richBlockMetrics(sb);
                blocks += m.blocks;
                chars += m.chars;
            }
            return { blocks, chars };
        }
        case 'details': {
            let blocks = 1;
            let chars = richTextRuneCount(b.summary);
            for (const sb of b.blocks) {
                const m = richBlockMetrics(sb);
                blocks += m.blocks;
                chars += m.chars;
            }
            return { blocks, chars };
        }
    }
}

function splitRunes(s: string, maxRunes: number): string[] {
    const cps = Array.from(s);
    if (cps.length <= maxRunes) return [s];
    const out: string[] = [];
    let offset = 0;
    while (offset < cps.length) {
        if (cps.length - offset <= maxRunes) {
            out.push(cps.slice(offset).join(''));
            break;
        }
        let lastNL = -1;
        for (let k = Math.floor(maxRunes / 2); k < maxRunes; k++) {
            if (cps[offset + k] === '\n') lastNL = k;
        }
        if (lastNL > 0) {
            out.push(cps.slice(offset, offset + lastNL).join(''));
            offset += lastNL + 1;
        } else {
            out.push(cps.slice(offset, offset + maxRunes).join(''));
            offset += maxRunes;
        }
    }
    return out;
}

function rowRuneCount(row: RichBlockTableCell[]): number {
    let total = 0;
    for (const c of row) total += richTextRuneCount(c.text);
    return total;
}

function isHeaderRow(row: RichBlockTableCell[]): boolean {
    return row.length > 0 && row.every(c => c.is_header === true);
}

function splitOversizedBlock(b: InputRichBlock): InputRichBlock[] {
    const m = richBlockMetrics(b);
    if (m.blocks <= MAX_RICH_MESSAGE_BLOCKS && m.chars <= MAX_RICH_MESSAGE_CHARS) {
        return [b];
    }

    if (b.type === 'table' && b.cells.length > 1) {
        const header = isHeaderRow(b.cells[0]) ? b.cells[0] : null;
        const headerChars = header ? rowRuneCount(header) : 0;
        const startIdx = header ? 1 : 0;
        const out: InputRichBlock[] = [];
        let cur: RichBlockTableCell[][] = [];
        let curBlocks = 1;
        let curChars = 0;
        const flush = () => {
            if (cur.length === 0) return;
            out.push({ type: 'table', cells: cur, is_bordered: true, is_striped: true });
            cur = [];
            curBlocks = 1;
            curChars = 0;
        };
        for (let idx = startIdx; idx < b.cells.length; idx++) {
            const rc = rowRuneCount(b.cells[idx]);
            let needBlocks = 1;
            let needChars = rc;
            if (cur.length === 0 && header) {
                needBlocks++;
                needChars += headerChars;
            }
            if (cur.length > 0 && (curBlocks + 1 > MAX_RICH_MESSAGE_BLOCKS || curChars + rc > MAX_RICH_MESSAGE_CHARS)) {
                flush();
                needBlocks = 1;
                needChars = rc;
                if (header) {
                    needBlocks++;
                    needChars += headerChars;
                }
            }
            if (cur.length === 0 && header) cur.push(header);
            cur.push(b.cells[idx]);
            curBlocks += needBlocks;
            curChars += needChars;
        }
        flush();
        if (out.length > 0) return out;
    }

    if (b.type === 'list' && b.items.length > 1) {
        const out: InputRichBlock[] = [];
        let cur: InputRichBlockListItem[] = [];
        let curBlocks = 1;
        let curChars = 0;
        const flush = () => {
            if (cur.length === 0) return;
            out.push({ type: 'list', items: cur });
            cur = [];
            curBlocks = 1;
            curChars = 0;
        };
        for (const it of b.items) {
            let ib = 1;
            let ic = 0;
            for (const sb of it.blocks) {
                const sm = richBlockMetrics(sb);
                ib += sm.blocks;
                ic += sm.chars;
            }
            if (cur.length > 0 && (curBlocks + ib > MAX_RICH_MESSAGE_BLOCKS || curChars + ic > MAX_RICH_MESSAGE_CHARS)) {
                flush();
            }
            cur.push(it);
            curBlocks += ib;
            curChars += ic;
        }
        flush();
        if (out.length > 0) return out;
    }

    if (b.type === 'pre' && typeof b.text === 'string') {
        const parts = splitRunes(b.text, MAX_RICH_MESSAGE_CHARS).filter(p => p !== '');
        if (parts.length > 0) {
            return parts.map(p => (b.language ? { type: 'pre', text: p, language: b.language } : { type: 'pre', text: p }));
        }
    }

    if (b.type === 'paragraph' && typeof b.text === 'string') {
        const parts = splitRunes(b.text, MAX_RICH_MESSAGE_CHARS).filter(p => p.trim() !== '');
        if (parts.length > 0) {
            return parts.map(p => ({ type: 'paragraph', text: p }));
        }
    }

    return [b];
}

function splitRichBlocks(blocks: InputRichBlock[]): InputRichMessage[] {
    const normalized: InputRichBlock[] = [];
    for (const b of blocks) {
        normalized.push(...splitOversizedBlock(b));
    }

    const msgs: InputRichMessage[] = [];
    let cur: InputRichBlock[] = [];
    let curBlocks = 0;
    let curChars = 0;
    const flush = () => {
        if (cur.length === 0) return;
        msgs.push({ blocks: cur });
        cur = [];
        curBlocks = 0;
        curChars = 0;
    };
    for (const b of normalized) {
        const m = richBlockMetrics(b);
        if (cur.length > 0 && (curBlocks + m.blocks > MAX_RICH_MESSAGE_BLOCKS || curChars + m.chars > MAX_RICH_MESSAGE_CHARS)) {
            flush();
        }
        cur.push(b);
        curBlocks += m.blocks;
        curChars += m.chars;
    }
    flush();
    return msgs;
}
