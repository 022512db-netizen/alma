// The numbered choices of a prompt waiting on an agent's screen, read from
// the text the pane shows. A port of the iOS client's PendingPrompt.

import { cellWidth, graphemes, textWidth } from './terminal';

export interface PromptOption {
    number: string;
    label: string;
    selected: boolean;
    /** Ticked or not in a multiple-choice question (`[✔]` / `[ ]`); null for a plain choice. */
    checked: boolean | null;
}

/** What the question is about, from the panel above it. */
export interface PromptContext {
    /** "Bash command · from the fork agent". */
    title: string;
    detail: string[];
    command: string | null;
    /** "Dangerous rm operation not ruled out …". */
    notes: string[];
    /** The panel runs past the top of the screen: no title, and the command on screen is the end of it. */
    clipped?: boolean;
    /** The screen's rows above the question, as it shows them, when they read as no panel. */
    raw?: string | null;
}

export interface PendingPrompt {
    question: string | null;
    options: PromptOption[];
    context: PromptContext | null;
    /** A multiple-choice question's closing row (`Submit`, or `Next`): its label, and its row, after the options it follows. */
    submit: { label: string; row: number } | null;
    /** The row the cursor is on. Rows run the options, with `submit` among them. */
    cursor: number | null;
    /** The keys line under the choices ("Esc to cancel · Tab to amend"). */
    hints?: string | null;
}

export function rowOfOption(p: PendingPrompt, i: number): number {
    return p.submit && i >= p.submit.row ? i + 1 : i;
}

/** Rows from the cursor down to `row`, negative when above. */
export function stepsTo(p: PendingPrompt, row: number): number | null {
    return p.cursor === null ? null : row - p.cursor;
}

/** Whether the option takes the user's own words: Claude Code's "Type something" row. */
export function isFreeText(p: PendingPrompt, i: number): boolean {
    const option = p.options[i];
    if (option.label.startsWith('Type something')) return true;
    if (!p.submit || option.checked === null) return false;
    let last = -1;
    p.options.forEach((o, k) => o.checked !== null && (last = k));
    return i === last;
}

const optionKey = (p: PendingPrompt) => JSON.stringify(p.options.map(o => [o.number, o.label, o.checked === null ? '-' : String(o.checked)]));

/** The same question with the same options, each ticked as before; only the cursor may differ. */
export function isSameQuestion(a: PendingPrompt, b: PendingPrompt): boolean {
    return a.question === b.question && a.submit?.label === b.submit?.label && a.submit?.row === b.submit?.row && optionKey(a) === optionKey(b);
}

export function samePrompt(a: PendingPrompt | null, b: PendingPrompt | null): boolean {
    if (!a || !b) return a === b;
    return (
        isSameQuestion(a, b) &&
        a.cursor === b.cursor &&
        (a.hints ?? null) === (b.hints ?? null) &&
        JSON.stringify(a.context) === JSON.stringify(b.context) &&
        JSON.stringify(a.options) === JSON.stringify(b.options)
    );
}

/** The keys that move the cursor `n` rows. */
export function moveKeys(n: number): string[] {
    return Array.from({ length: Math.abs(n) }, () => (n < 0 ? 'up' : 'down'));
}

const FRAME = /^[│┃║\s]+|[│┃║\s]+$/g;
const OPTION = /^([❯›>]\s*)?(\d{1,2})[.)]\s+(.+)$/u;
const CLOSING = /^([❯›>]\s*)?(Submit|Next)(\s{3,}.*)?$/u;
const BOX = /^\[([ xX✓✔☒])\]\s+/u;

/** The last numbered list (1, 2, …) on screen, and the line above it. `screen` has no escapes. */
const HC_OPEN = /<hc(\s[^>]*)?>/;

/**
 * A HERDR Core note typed into a lead agent (`<hc>t7 build exited. Last lines: …</hc>`,
 * `<hc from="t6k">…</hc>`) quotes another agent's screen: its numbered choices and "Esc to cancel" are not a
 * dialog here, so its rows are blanked before reading (X: @Orz_C). A note cut off by the input box ends at
 * the box's rule. As desktop-native's herdr.blankHcNotes.
 */
export function blankHcNotes(lines: string[]): string[] {
    let out: string[] | null = null;
    let inside = false;
    lines.forEach((l, i) => {
        let blank = false;
        if (inside) {
            if (/^[─━═]{3,}$/.test(l.replace(FRAME, ''))) inside = false;
            else {
                blank = true;
                inside = !l.includes('</hc>');
            }
        } else {
            const m = HC_OPEN.exec(l);
            if (m) {
                blank = true;
                inside = !l.slice(m.index + m[0].length).includes('</hc>');
            }
        }
        if (blank) {
            out ??= lines.slice();
            out[i] = '';
        }
    });
    return out ?? lines;
}

export function parsePrompt(screen: string): PendingPrompt | null {
    // The choices are among the last 40 rows; what they are about may reach the top of the screen (a long
    // command), so the whole screen is kept.
    let whole = blankHcNotes(screen.split('\n'));
    const off = Math.max(0, whole.length - 40);
    let raw = whole.slice(off);
    // A panel beside the prompt (Claude Code's diff view) shares its rows: keep only what is left of the divider.
    const divider = dividerColumn(raw);
    if (divider !== null) {
        whole = whole.map(l => prefixColumns(l, divider));
        raw = whole.slice(off);
    }
    const lines = raw.map(l => l.replace(FRAME, ''));
    type Submit = { label: string; after: number; selected: boolean };
    let best: { start: number; options: PromptOption[]; submit: Submit | null } | null = null;
    let current: PromptOption[] = [];
    let submit: Submit | null = null;
    let start = 0;
    lines.forEach((line, i) => {
        const close = CLOSING.exec(line);
        if (close && current.length && current.some(o => o.checked !== null)) {
            submit = { label: close[2], after: current.length, selected: close[1] !== undefined };
            if (current.length >= 2) best = { start, options: current, submit };
            return;
        }
        const m = OPTION.exec(line);
        if (!m) return;
        const n = m[2];
        if (n === '1') {
            current = [];
            submit = null;
            start = i;
        } else if (n !== String(current.length + 1)) {
            current = [];
            submit = null;
            return;
        }
        let label = m[3];
        let checked: boolean | null = null;
        const box = BOX.exec(label);
        if (box) {
            checked = box[1] !== ' ';
            label = label.slice(box[0].length);
        }
        current = [...current, { number: n, label, selected: m[1] !== undefined, checked }];
        if (current.length >= 2) best = { start, options: current, submit };
    });
    const found = best as { start: number; options: PromptOption[]; submit: Submit | null } | null;
    if (!found) return trustChoice(lines);
    const above = lines.slice(0, found.start);
    const question = [...above].reverse().find(l => l !== '' && ![...l].every(c => '─━═╭╮╰╯'.includes(c))) ?? null;
    const prompt: PendingPrompt = { question, options: found.options, context: null, submit: null, cursor: null };
    const q = question === null ? -1 : above.lastIndexOf(question);
    if (q >= 0) prompt.context = promptContext(whole, off + q);
    const h = hintRow(raw);
    if (h > found.start) prompt.hints = raw[h].replace(FRAME, '');
    if (found.submit) prompt.submit = { label: found.submit.label, row: found.submit.after };
    if (found.submit?.selected) prompt.cursor = found.submit.after;
    else {
        const i = found.options.findIndex(o => o.selected);
        if (i >= 0) prompt.cursor = rowOfOption(prompt, i);
    }
    return prompt;
}

const TRUST_OPTION = /^([❯›>]\s*)?((?:Yes|No)\b.*)$/u;

/**
 * Claude Code's "Do you trust this folder?" screen, whose two choices have
 * no numbers ("❯ No, exit" above "Yes, I trust this folder"): numbered here
 * in screen order, so `alma herdr answer --option` can pick one. Only with a
 * question about trusting a folder above, a Yes and a No, and the cursor on one.
 */
function trustChoice(lines: string[]): PendingPrompt | null {
    let end = lines.length - 1;
    while (end >= 0 && !TRUST_OPTION.test(lines[end])) end--;
    let start = end;
    while (start > 0 && TRUST_OPTION.test(lines[start - 1])) start--;
    if (end < 0 || end - start < 1) return null;
    const options: PromptOption[] = lines.slice(start, end + 1).map((l, i) => {
        const m = TRUST_OPTION.exec(l)!;
        return { number: String(i + 1), label: m[2], selected: m[1] !== undefined, checked: null };
    });
    if (!options.some(o => o.label.startsWith('Yes')) || !options.some(o => o.label.startsWith('No'))) return null;
    const cursor = options.findIndex(o => o.selected);
    if (cursor < 0) return null;
    const asks = lines.slice(0, start).filter(l => /\btrust\b/i.test(l) && /\b(folder|files|directory|contents|project|workspace)\b/i.test(l));
    if (!asks.length) return null;
    const question = [...asks].reverse().find(l => l.includes('?')) ?? asks[asks.length - 1];
    return { question, options, context: null, submit: null, cursor };
}

const HINT =
    /(\b(enter|return)\b|⏎|↵)\s*(to\s+)?(select|confirm|continue|submit|choose|toggle)\b|\besc(ape)?\b\s*(to\s+)?(cancel|go back|back|close|dismiss|exit|skip)\b/i;

/** The last line that gives the dialog's keys, among the last six with text; -1 for none. */
function hintRow(lines: string[]): number {
    let seen = 0;
    for (let i = lines.length - 1; i >= 0 && seen < 6; i--) {
        const t = lines[i].replace(FRAME, '');
        if (!t) continue;
        seen++;
        // A hint in brackets belongs to a status line: "⠋ Thinking... (Esc to cancel)".
        if (HINT.test(t.replace(/\([^()]*\)/g, ''))) return i;
    }
    return -1;
}

const allIn = (s: string, set: string) => [...s].every(c => set.includes(c));
const isBlank = (g: string) => g.trim() === '';

/** How wide s's first word is, up to a space: the unit the terminal's word wrap moves (a run of CJK is one too). */
function firstWordCells(s: string): number {
    let n = 0;
    for (const g of graphemes(s)) {
        if (isBlank(g)) break;
        n += cellWidth(g);
    }
    return n;
}

function lastWordCells(s: string): number {
    const gs = graphemes(s);
    let n = 0;
    for (let k = gs.length - 1; k >= 0 && !isBlank(gs[k]); k--) n += cellWidth(gs[k]);
    return n;
}

/** Rows as the screen shows them, less the indent they share and the blank rows around them. */
function screenText(rows: string[]): string {
    let lo = 0;
    let hi = rows.length;
    while (lo < hi && !rows[lo].trim()) lo++;
    while (hi > lo && !rows[hi - 1].trim()) hi--;
    if (lo === hi) return '';
    let indent = -1;
    for (const l of rows.slice(lo, hi)) {
        if (!l.trim()) continue;
        const n = l.length - l.replace(/^ +/, '').length;
        if (indent < 0 || n < indent) indent = n;
    }
    return rows
        .slice(lo, hi)
        .map(l => l.replace(/ +$/, '').slice(indent))
        .join('\n');
}

/**
 * What the question at row q is about, from the rows above it, by their shape rather than their count: up to the
 * rule that opens the panel (─ or ╭), or to the top of the screen when the panel is taller than it (clipped). In it,
 * blocks part at blank and dashed (╌) rows, and a block's rows are quoted (│) or not: the title and detail, then the
 * command (the first quoted block), then notes. An older panel boxes it (╭) with the command indented. When none of
 * this fits, `raw` keeps the rows as the screen shows them. A port of desktop-native's promptContext.
 */
function promptContext(raw: string[], q: number): PromptContext | null {
    let i = q - 1;
    while (i >= 0) {
        const t = raw[i].trim();
        if (t && allIn(t, '─━═╭╮')) break;
        i--;
    }
    const clipped = i < 0;
    const region = raw.slice(i + 1, q);
    let boxed = !clipped && raw[i].trim().startsWith('╭');
    if (clipped) {
        // A box whose top is off the screen: its rows end in │ too.
        const rows = region.map(l => l.trim()).filter(Boolean);
        boxed = rows.length > 0 && rows.every(t => t.startsWith('│') && t.endsWith('│') && [...t].length >= 2);
    }
    // Where the panel's rows wrap: a column short of its rules' width (or, with none, the screen's).
    let width = 0;
    for (const l of raw.slice(Math.max(i, 0), q)) {
        const t = l.trim();
        if (t && allIn(t, '─━═╭╮╌┄┈╍')) width = Math.max(width, textWidth(l.replace(/ +$/, '')));
    }
    if (width === 0) for (const l of raw) width = Math.max(width, textWidth(l.replace(/ +$/, '')));
    width--;

    type Row = { text: string; cells: number };
    type Block = { quoted: boolean; indented: boolean; rows: Row[] };
    const blocks: Block[] = [];
    let open = false;
    for (let line of region) {
        line = line.replace(/ +$/, '');
        let edge = width;
        let indented = /^ {3}/.test(line);
        if (boxed) {
            const lead = line.length - line.replace(/^ +/, '').length;
            line = line.slice(lead);
            if (line.startsWith('│')) line = line.slice(1);
            if (line.endsWith('│')) {
                line = line.slice(0, -1);
                edge = width - 2;
            }
            indented = /^ {3}/.test(line);
            line = ' '.repeat(lead + 1) + line.replace(/ +$/, '');
        }
        const t = line.trim();
        if (!t || allIn(t, '╌┄┈╍')) {
            open = false;
            continue;
        }
        const quoted = t.startsWith('│');
        // The bar and the one space after it; the rest is the text's own indent (a heredoc's, a script's).
        const text = quoted ? t.slice(1).replace(/^ /, '') : t;
        const r: Row = { text, cells: textWidth(line) + (width - edge) };
        const last = blocks[blocks.length - 1];
        if (open && last && last.quoted === quoted) last.rows.push(r);
        else {
            blocks.push({ quoted, indented, rows: [r] });
            open = true;
        }
    }
    // Rows the terminal wrapped go back together, the line breaks the text has stay: a row ended where the text did
    // when the next row's first word would have fit after it. A word too long for a row (a path, a run of CJK) was
    // cut at the edge: it goes back together without a space.
    const unwrap = (rows: Row[]) => {
        const out: string[] = [];
        rows.forEach((r, k) => {
            const prev = rows[k - 1];
            if (prev && prev.cells + 1 + firstWordCells(r.text) > width) {
                const full = prev.cells + cellWidth(graphemes(r.text)[0] ?? '') > width;
                const sep = full && lastWordCells(prev.text) + firstWordCells(r.text) > width - 4 ? '' : ' ';
                out[out.length - 1] += sep + r.text;
            } else out.push(r.text);
        });
        return out;
    };
    const lines = (b: Block) => unwrap(b.rows).join('\n');
    const prose = (b: Block) => b.rows.map(r => r.text.trim()).join(' ');
    const rawText = (): PromptContext | null => {
        const text = screenText(region);
        return text ? { title: '', detail: [], command: null, notes: [], ...(clipped && { clipped }), raw: text } : null;
    };
    if (!blocks.length) return null;
    const context: PromptContext = { title: '', detail: [], command: null, notes: [], ...(clipped && { clipped }) };
    let rest = blocks;
    if (!clipped || (!blocks[0].quoted && !(boxed && blocks[0].indented))) {
        if (blocks[0].quoted) return rawText();
        const head = unwrap(blocks[0].rows);
        // The top of the screen is part of something taller: no title.
        if (clipped) context.detail.push(...head);
        else {
            context.title = head[0];
            context.detail.push(...head.slice(1));
        }
        rest = blocks.slice(1);
    }
    const c = rest.findIndex(b => b.quoted);
    if (c >= 0) {
        context.command = lines(rest[c]);
        for (const b of rest.slice(0, c)) context.detail.push(prose(b));
        for (const b of rest.slice(c + 1)) context.notes.push(prose(b));
    } else if (boxed && rest[0]?.indented) {
        // With the box's top gone, so is where the command began: all of it is the command.
        context.command = clipped ? lines(rest[0]) : rest[0].rows[0].text;
        if (!clipped) context.detail.push(...rest[0].rows.slice(1).map(r => r.text));
        for (const b of rest.slice(1)) context.notes.push(prose(b));
    } else {
        return rawText();
    }
    return context;
}

const BARS = new Set('│┃║');

/**
 * The display column of a vertical divider that most rows cross, such as a side panel's edge (Claude Code's /diff
 * panel). The panel draws its edge down rows left blank too, so a mostly empty screen still counts them; at least two
 * rows need text on its left, so a box's left edge never counts.
 */
export function dividerColumn(lines: string[]): number | null {
    const hits = new Map<number, number>();
    const texted = new Map<number, number>();
    let rows = 0;
    for (const line of lines) {
        if (!/\S/.test(line)) continue;
        rows++;
        let col = 0;
        let text = false;
        for (const ch of graphemes(line)) {
            if (BARS.has(ch)) {
                if (col > 0) hits.set(col, (hits.get(col) ?? 0) + 1);
                if (text) texted.set(col, (texted.get(col) ?? 0) + 1);
            } else if (/\S/.test(ch)) text = true;
            col += cellWidth(ch);
        }
    }
    let top: [number, number] | null = null;
    for (const e of hits) {
        if ((texted.get(e[0]) ?? 0) < 2) continue;
        if (!top || e[1] > top[1] || (e[1] === top[1] && e[0] < top[0])) top = e;
    }
    if (rows < 4 || !top || top[1] * 2 < rows) return null;
    return top[0];
}

/** The part of `line` drawn left of display column `columns`. */
function prefixColumns(line: string, columns: number): string {
    let col = 0;
    let out = '';
    for (const ch of graphemes(line)) {
        col += cellWidth(ch);
        if (col > columns) break;
        out += ch;
    }
    return out;
}
