/**
 * The shape of a compaction summary ("context checkpoint", postmortem/357).
 *
 * The prompts (context-compactor.ts) ask for four fixed headings — the
 * "## Active work" block (its fields are active-work's), then Constraints,
 * Decisions and Context — but a model may reorder them, skip an empty one or,
 * on a merge, quietly drop a standing rule or an identifier it judged stale.
 * finalizeSummary makes the two properties that must survive any number of
 * compactions hold in code:
 *   1. the skeleton: every heading of SUMMARY_SECTIONS, once, in order
 *      ("None" under an empty one), a heading of the model's own folded
 *      into Context as a "### " topic;
 *   2. the hard facts: a line of the previous summary's Constraints, or of
 *      its Active work "Hard facts" field, whose verbatim values (`code
 *      spans`, "quotes") are no longer anywhere in the new summary comes back
 *      — unless the new summary has a line with the same label there (the
 *      value was updated, "- iOS build: `…`").
 * The other Active work fields are left as the model wrote them: filling a
 * missing one would hide it from ensureActiveWork's carry-over.
 * A reply with none of the headings (an older layout, a stub) is returned as is.
 *
 * server-go/internal/compaction/checkpoint.go is the Go port; both run the
 * cases in server-go/internal/compaction/testdata/checkpoint_cases.json.
 */

export const SUMMARY_SECTIONS = ['Active work', 'Constraints', 'Decisions', 'Context'] as const;

const ACTIVE_WORK = 0;
const CONSTRAINTS = 1;
const CONTEXT = 3;
const FACTS_LABEL = 'Hard facts (verbatim)';

interface Section {
    title: string;
    lines: string[];
}

function trimSpaces(s: string): string {
    return s.replace(/^[ \t\r]+/, '').replace(/[ \t\r]+$/, '');
}

function parseSections(text: string): { preamble: string[]; sections: Section[] } {
    const preamble: string[] = [];
    const sections: Section[] = [];
    for (const raw of text.split('\n')) {
        const line = raw.replace(/\r$/, '');
        const m = /^##[ \t]+(.+)$/.exec(line);
        if (m) {
            sections.push({ title: trimSpaces(m[1]), lines: [] });
            continue;
        }
        (sections.length ? sections[sections.length - 1].lines : preamble).push(line);
    }
    return { preamble, sections };
}

/** The SUMMARY_SECTIONS index of a heading ("## 2. Constraints:" included), or -1. */
function sectionIndex(title: string): number {
    const t = trimSpaces(title.replace(/^[0-9]+[.)][ \t]*/, '').replace(/[:：][ \t]*$/, '')).toLowerCase();
    return SUMMARY_SECTIONS.findIndex(s => s.toLowerCase() === t);
}

function trimBlankLines(lines: string[]): string[] {
    let a = 0;
    let b = lines.length;
    while (a < b && trimSpaces(lines[a]) === '') a++;
    while (b > a && trimSpaces(lines[b - 1]) === '') b--;
    return lines.slice(a, b);
}

const NONE = /^([-*][ \t]+)?none\b/i;

function isNone(lines: string[]): boolean {
    return lines.length === 1 && NONE.test(trimSpaces(lines[0]));
}

const BULLET = /^[ \t]*[-*][ \t]+/;
/** An Active work field line, "- **Label:** value" (active-work's FIELD_RE). */
const FIELD = /^ ?[-*][ \t]+\*\*(.+?)\*\*[ \t]*:?[ \t]*(.*)$/;
const FACTS_FIELD = /fact|事实/i;

/** The verbatim values of a line: `code spans` and quoted text. */
export function hardTokens(line: string): string[] {
    const out: string[] = [];
    for (const re of [/`([^`\n]+)`/g, /"([^"\n]+)"/g, /“([^”\n]+)”/g, /「([^」\n]+)」/g]) {
        for (const m of line.matchAll(re)) {
            const t = trimSpaces(m[1]);
            if (t.length >= 2) out.push(t);
        }
    }
    return out;
}

/** An identifier with its digit runs collapsed: `MAS-4471-2201` → `mas-0-0`, a newer value of the same thing has the same shape. */
export const shapeOf = (s: string) => s.toLowerCase().replace(/\d+/g, '0');

/**
 * Whether `now`, a line under the label of `old`, updates it: each value
 * `old` names that `now` lacks has a newer one of its shape in `now`
 * (`0.4.1285` → `0.4.1289`). "- Worktrees: `~/dev/wt/alma-voice-fix`" does
 * not update "- Worktrees: `~/dev/wt/alma-ticket-export`": that worktree is
 * another one, and the first is still open.
 */
export function updatesValues(oldValues: string[], nowValues: string[]): boolean {
    const lost = oldValues.filter(v => !nowValues.includes(v));
    return lost.every(v => nowValues.some(n => !oldValues.includes(n) && shapeOf(n) === shapeOf(v)));
}

/** "- Desktop release: `0.4.1277`" → "desktop release"; '' when the line has no plain label. */
export function labelOf(line: string): string {
    const body = line.replace(BULLET, '');
    const colon = body.search(/[:：]/);
    if (colon <= 0) return '';
    const prefix = body.slice(0, colon);
    if (/[`"“「]/.test(prefix) || prefix.length > 60) return '';
    return trimSpaces(prefix.replace(/\*/g, '')).toLowerCase();
}

/** A fact line's values: its hard tokens, or else the text after its label. */
function factTokens(line: string): string[] {
    const tokens = hardTokens(line);
    if (tokens.length || !labelOf(line)) return tokens;
    const body = line.replace(BULLET, '');
    const value = trimSpaces(body.slice(body.search(/[:：]/) + 1));
    return value.length >= 2 ? [value] : [];
}

/** Where the Hard facts field of an Active work body is: its field line and the end of its sub-lines. */
function factsField(body: string[]): { at: number; end: number } | null {
    const at = body.findIndex(line => {
        const m = FIELD.exec(line);
        return m !== null && FACTS_FIELD.test(m[1]);
    });
    if (at < 0) return null;
    let end = at + 1;
    while (end < body.length && !FIELD.exec(body[end]) && !/^#{1,3}[ \t]/.test(body[end])) end++;
    while (end > at + 1 && trimSpaces(body[end - 1]) === '') end--;
    return { at, end };
}

/** The fact lines of an Active work body: the field's inline value when it is one, and its bullets. */
function factLines(body: string[]): string[] {
    const f = factsField(body);
    if (!f) return [];
    const out: string[] = [];
    const inline = trimSpaces(FIELD.exec(body[f.at])![2]);
    if (inline && !NONE.test(inline)) out.push(`- ${inline}`);
    for (const line of body.slice(f.at + 1, f.end)) if (BULLET.test(line)) out.push(line);
    return out;
}

/**
 * The labels that name one value: on exactly one distinct line of `lines`. A
 * label on several ("- path: …" ×10) names a list, and a new line under it is
 * another item, not an update.
 */
export function singleLabels(lines: string[]): Set<string> {
    const count = new Map<string, number>();
    for (const line of new Set(lines.map(trimSpaces))) {
        const label = labelOf(line);
        if (label) count.set(label, (count.get(label) ?? 0) + 1);
    }
    return new Set([...count].filter(([, n]) => n === 1).map(([label]) => label));
}

/**
 * Lines of `prev` missing from `summary` and not updated: `current` has a line
 * under the same label, a label each side uses once (singleLabels), and when
 * the old line names identifiers, the new one has a newer value of each it
 * lost (updatesValues).
 */
function dropped(prev: string[], current: string[], summary: string, tokensOf: (line: string) => string[]): string[] {
    const was = singleLabels(prev);
    const now = singleLabels(current);
    const nowByLabel = new Map(current.map(line => [labelOf(line), line] as const));
    return prev.filter(line => {
        const tokens = tokensOf(line);
        if (!tokens.length || tokens.every(t => summary.includes(t))) return false;
        const label = labelOf(line);
        if (!(label && was.has(label) && now.has(label))) return true;
        const hard = hardTokens(line);
        return hard.length > 0 && !updatesValues(hard, hardTokens(nowByLabel.get(label)!));
    });
}

/**
 * Words that make a user line a rule: must / never / by default / remember /
 * from now on, "when X, use Y", "before X, first Y", use / prefer / avoid.
 * 要 and 别 count only as words of their own (not 需要, 主要, 要不, 特别, 别人).
 */
const RULE_CUE =
    /一定|必须|务必|不要|不用|不必|无需|直接|不许|不能|不准|禁止|每次|每回|总是|永远|以后|今后|一律|始终|都要|都得|只能|只用|记得|记住|默认|千万|不再|忽略|统一|优先|时(?:用|要|先|别|不|都|只)|前先|后再|(?:^|[^需主重只想])要(?:[^是不么]|$)|(?:^|[^特区分差告类识级个性])别(?:[^人的处]|$)|\b(?:always|never|must|don't|do not|every time|from now on|make sure|remember|use|prefer|avoid|stop)\b/i;
/** A line that asks: a question mark at its end, or 吗/呢 asking. */
export const QUESTION = /[?？]$|[吗呢][?？]/;
/** A request for one step ("帮我…一下", "can you"), a rule only with a word of lasting (LASTING). */
const ONE_STEP = /一下|帮我|帮忙|麻烦|赶紧|\b(?:please|can you|could you)\b/i;
const LASTING = /以后|今后|每次|每回|总是|永远|一律|始终|\b(?:always|never|every time|from now on)\b/i;

/**
 * Whether a line only asks or asks for one step: a question, or "帮我…一下"
 * without a word of lasting. Never a rule.
 */
function asksOnce(text: string): boolean {
    return QUESTION.test(text) || (ONE_STEP.test(text) && !LASTING.test(text));
}

/**
 * Whether a user line reads as a standing rule (RULE_CUE, not asksOnce): the
 * gap pass's kept user lines go into Constraints only then. A request, a bug
 * report or chat is not one; the model's own Constraints lines are left as
 * it wrote them.
 */
export function ruleLike(line: string): boolean {
    const text = trimSpaces(line.replace(BULLET, ''));
    return RULE_CUE.test(text) && !asksOnce(text);
}

/**
 * Whether a previous Constraints line a merge dropped is put back: all but a
 * question or a one-step request (asksOnce). Looser than ruleLike: a rule
 * without a rule word ("不用开 PR") must not be lost, and the model may drop
 * the rest.
 */
function keepsRule(line: string): boolean {
    return !asksOnce(trimSpaces(line.replace(BULLET, '')));
}

/** The bullet texts of `body`, trimmed: what an added line must not repeat. */
function bulletTexts(body: string[]): Set<string> {
    return new Set(body.filter(line => BULLET.test(line)).map(line => trimSpaces(line.replace(BULLET, ''))));
}

/** `values` not in `have` and not repeated, `have` taking the ones kept. */
function fresh(values: string[], have: Set<string>): string[] {
    const out: string[] = [];
    for (const v of values) {
        const t = trimSpaces(v);
        if (have.has(t)) continue;
        have.add(t);
        out.push(v);
    }
    return out;
}

/** `lines` ("- …") appended to Constraints, its "None" replaced; a line it already has is not added again. The count added. */
function addRules(bodies: string[][], lines: string[]): number {
    lines = fresh(lines.map(line => line.replace(/[ \t\r]+$/, '')), isNone(bodies[CONSTRAINTS]) ? new Set() : new Set([...bodies[CONSTRAINTS]].map(trimSpaces)));
    if (!lines.length) return 0;
    if (isNone(bodies[CONSTRAINTS])) bodies[CONSTRAINTS] = [];
    bodies[CONSTRAINTS].push(...lines);
    return lines.length;
}

/**
 * `values` appended under Active work's Hard facts field (made when missing);
 * one Active work already has, or a repeat, is not added again (gap items
 * that share a line all return that line). The count added.
 */
function addFacts(bodies: string[][], values: string[]): number {
    values = fresh(values, isNone(bodies[ACTIVE_WORK]) ? new Set() : bulletTexts(bodies[ACTIVE_WORK]));
    if (!values.length) return 0;
    const lines = values.map(v => `  - ${v}`);
    let body = isNone(bodies[ACTIVE_WORK]) ? [] : bodies[ACTIVE_WORK];
    const f = factsField(body);
    if (!f) {
        body = [...body, `- **${FACTS_LABEL}:**`, ...lines];
    } else {
        const m = FIELD.exec(body[f.at])!;
        const inline = trimSpaces(m[2]);
        const head = inline && !NONE.test(inline) ? [`- **${m[1].replace(/:$/, '')}:**`, `  - ${inline}`] : [`- **${m[1].replace(/:$/, '')}:**`];
        body = [...body.slice(0, f.at), ...head, ...body.slice(f.at + 1, f.end), ...lines, ...body.slice(f.end)];
    }
    bodies[ACTIVE_WORK] = body;
    return values.length;
}

/** A bullet that opens with a quote of the user: the quoted text. */
const QUOTE_BULLET = /^[ \t]*[-*][ \t]+(?:"([^"\n]+)"|“([^”\n]+)”|「([^」\n]+)」)/;
const FENCE = /^[ \t]*(?:```|~~~)/;
const indentOf = (line: string) => /^[ \t]*/.exec(line)![0].length;

/**
 * Each quote of the user said once. A model may write one quote under
 * Original request and again in Constraints (Flash, at a third compaction);
 * one copy stays: the Constraints one when the quote reads as a rule
 * (ruleLike), else the first outside Constraints, so a request is not filed
 * as a rule. Hard facts lines, lines in a code fence and lines with
 * sub-lines stay. The date after the quote does not count.
 */
function dedupeQuotes(bodies: string[][]): void {
    type At = { i: number; j: number; fact: boolean };
    const seen = new Map<string, At[]>();
    bodies.forEach((body, i) => {
        const f = i === ACTIVE_WORK ? factsField(body) : null;
        let fenced = false;
        body.forEach((line, j) => {
            if (FENCE.test(line)) fenced = !fenced;
            const m = fenced ? null : QUOTE_BULLET.exec(line);
            if (!m) return;
            const next = body[j + 1];
            if (next !== undefined && trimSpaces(next) && indentOf(next) > indentOf(line)) return;
            const key = trimSpaces(m[1] ?? m[2] ?? m[3]);
            const at = seen.get(key) ?? [];
            at.push({ i, j, fact: f !== null && j > f.at && j < f.end });
            seen.set(key, at);
        });
    });
    const drop = new Set<string>();
    for (const [key, at] of seen) {
        if (at.length < 2) continue;
        const keep =
            (ruleLike(key) && at.find(a => a.i === CONSTRAINTS)) || at.find(a => a.fact) || at.find(a => a.i !== CONSTRAINTS) || at[0];
        for (const a of at) if (a !== keep && !a.fact) drop.add(`${a.i}:${a.j}`);
    }
    if (!drop.size) return;
    bodies.forEach((body, i) => {
        bodies[i] = trimBlankLines(body.filter((_, j) => !drop.has(`${i}:${j}`)));
    });
}

/** Whether a summary is in the checkpoint layout: it has one of SUMMARY_SECTIONS' headings. */
export function isCheckpoint(summary: string): boolean {
    return parseSections(summary).sections.some(s => sectionIndex(s.title) >= 0);
}

/** A bullet the model wrapped whole in backticks, its own bullet inside: "- `- Port: `17883``". */
const WRAPPED = /^([ \t]*(?:[-*]|[0-9]+\.)[ \t]+)`[-*][ \t]+(.*)$/;

/**
 * The lines of `text` with each WRAPPED bullet unwrapped, "- `- Port: `17883``"
 * → "- Port: `17883`": the outer backticks and the inner bullet go, a run of
 * backticks (a span the wrapping doubled, at every compaction once more)
 * becomes one, and a backtick left unpaired at the end goes.
 */
export function unwrapBullets(text: string): string {
    return text
        .split('\n')
        .map(line => {
            const m = WRAPPED.exec(line);
            if (!m) return line;
            let body = m[2].replace(/`{2,}/g, '`');
            if ((body.match(/`/g) ?? []).length % 2 === 1 && body.endsWith('`')) body = body.slice(0, -1);
            return m[1] + body;
        })
        .join('\n');
}

/**
 * The summary in its fixed shape, with the previous summary's lost hard facts
 * put back (`restored` counts them) and `extra` (the gap pass's kept items,
 * compaction-gaps.ts) added: facts under Hard facts, rules under Constraints.
 */
export function finalizeSummary(
    summary: string,
    previousSummary: string | null,
    extra?: { facts: string[]; rules: string[] }
): { summary: string; restored: number } {
    summary = unwrapBullets(summary);
    previousSummary = previousSummary && unwrapBullets(previousSummary);
    const parsed = parseSections(summary);
    if (!parsed.sections.some(s => sectionIndex(s.title) >= 0)) return { summary, restored: 0 };

    const bodies: string[][] = SUMMARY_SECTIONS.map(() => []);
    const others: Section[] = [];
    for (const s of parsed.sections) {
        const i = sectionIndex(s.title);
        if (i < 0) {
            others.push(s);
            continue;
        }
        const lines = trimBlankLines(s.lines);
        if (bodies[i].length && lines.length) bodies[i].push('');
        bodies[i].push(...lines);
    }

    let restored = 0;
    if (previousSummary) {
        const prev: string[][] = SUMMARY_SECTIONS.map(() => []);
        for (const s of parseSections(previousSummary).sections) {
            const i = sectionIndex(s.title);
            if (i >= 0) prev[i].push(...s.lines);
        }

        const lostRules = dropped(
            prev[CONSTRAINTS].filter(line => BULLET.test(line) && keepsRule(line)),
            bodies[CONSTRAINTS],
            summary,
            hardTokens
        );
        restored += addRules(bodies, lostRules);

        const lostFacts = dropped(factLines(prev[ACTIVE_WORK]), factLines(bodies[ACTIVE_WORK]), summary, factTokens);
        restored += addFacts(
            bodies,
            lostFacts.map(line => trimSpaces(line.replace(BULLET, '')))
        );
    }
    if (extra) {
        addRules(
            bodies,
            extra.rules.map(r => `- ${r}`)
        );
        addFacts(bodies, extra.facts);
    }

    // A section of the model's own goes under Context as a "### " topic: the note keeps its four headings.
    for (const s of others) {
        const body = trimBlankLines(s.lines);
        if (!body.length) continue;
        if (isNone(bodies[CONTEXT])) bodies[CONTEXT] = [];
        if (bodies[CONTEXT].length) bodies[CONTEXT].push('');
        bodies[CONTEXT].push(`### ${s.title}`, ...body);
    }

    dedupeQuotes(bodies);

    const out: string[] = [];
    const preamble = trimBlankLines(parsed.preamble);
    if (preamble.length) out.push(preamble.join('\n'));
    SUMMARY_SECTIONS.forEach((name, i) => {
        const body = bodies[i].length ? bodies[i] : ['None'];
        out.push(`## ${name}\n${body.join('\n')}`);
    });
    return { summary: out.join('\n\n'), restored };
}
