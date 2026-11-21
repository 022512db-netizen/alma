// The numbered choices of a prompt waiting on an agent's screen, read from
// the text the pane shows. A port of the iOS client's PendingPrompt.

import { cellWidth, graphemes } from './terminal';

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
}

export interface PendingPrompt {
    question: string | null;
    options: PromptOption[];
    context: PromptContext | null;
    /** A multiple-choice question's closing row (`Submit`, or `Next`): its label, and its row, after the options it follows. */
    submit: { label: string; row: number } | null;
    /** The row the cursor is on. Rows run the options, with `submit` among them. */
    cursor: number | null;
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
export function parsePrompt(screen: string): PendingPrompt | null {
    let raw = screen.split('\n').slice(-40);
    // A panel beside the prompt (Claude Code's diff view) shares its rows: keep only what is left of the divider.
    const divider = dividerColumn(raw);
    if (divider !== null) raw = raw.map(l => prefixColumns(l, divider));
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
    if (q >= 0) prompt.context = promptContext(raw, q);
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

/** The panel between the rule above the question and the question. */
function promptContext(raw: string[], q: number): PromptContext | null {
    const rule = new Set('─━═╭╮');
    let i = q - 1;
    while (i >= 0 && q - i <= 30) {
        const t = raw[i].trim();
        if (t && [...t].every(c => rule.has(c))) break;
        i--;
    }
    if (i < 0 || q - i > 30) return null;
    const boxed = raw[i].trim().startsWith('╭');

    // Paragraphs, split at blank and dashed lines; quoted ones are `│ …`.
    const blocks: { quoted: boolean; indented: boolean; lines: string[] }[] = [];
    let open = false;
    for (let line of raw.slice(i + 1, q)) {
        if (boxed) {
            line = line.trim();
            if (line.startsWith('│')) line = line.slice(1);
            if (line.endsWith('│')) line = line.slice(0, -1);
        }
        const t = line.trim();
        if (!t || [...t].every(c => '╌┄┈╍'.includes(c))) {
            open = false;
            continue;
        }
        const quoted = t.startsWith('│');
        const text = quoted ? t.slice(1).trim() : t;
        const indented = /^ {3}/.test(line);
        const last = blocks[blocks.length - 1];
        if (open && last && last.quoted === quoted) last.lines.push(text);
        else {
            blocks.push({ quoted, indented, lines: [text] });
            open = true;
        }
    }
    const head = blocks[0];
    if (!head || head.quoted || !head.lines.length) return null;
    const title = head.lines[0];
    // The terminal wrapped a command at its width, between words.
    const join = (ls: string[]) => ls.join(/command/i.test(title) ? ' ' : '\n');
    const context: PromptContext = { title, detail: head.lines.slice(1), command: null, notes: [] };
    const rest = blocks.slice(1);
    const c = rest.findIndex(b => b.quoted);
    if (c >= 0) {
        context.command = join(rest[c].lines);
        for (const b of rest.slice(0, c)) context.detail.push(b.lines.join(' '));
        for (const b of rest.slice(c + 1)) context.notes.push(b.lines.join(' '));
    } else if (boxed && rest[0]?.indented) {
        context.command = rest[0].lines[0];
        context.detail.push(...rest[0].lines.slice(1));
        for (const b of rest.slice(1)) context.notes.push(b.lines.join(' '));
    } else {
        return null;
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
