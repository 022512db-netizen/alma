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

import { looksLikeHandle } from './compaction-identifiers';

export const SUMMARY_SECTIONS = ['Active work', 'Constraints', 'Decisions', 'Context'] as const;

/**
 * Hard ceilings on carried-over Constraints and Hard facts so repeated
 * compactions in long-lived threads stay strictly bounded instead of growing
 * until the summary exceeds the segment being compacted (Discord: iamguantik).
 */
export const MAX_CONSTRAINTS_LINES = 25;
export const MAX_CONSTRAINTS_CHARS = 3000;
export const MAX_HARD_FACTS_LINES = 30;
export const MAX_HARD_FACTS_CHARS = 3600;

const ACTIVE_WORK = 0;
const CONSTRAINTS = 1;
const DECISIONS = 2;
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
const LIST_BULLET = /^[ \t]*(?:[-*]|[0-9]+\.)[ \t]+/;
/** An Active work field line, "- **Label:** value" (active-work's FIELD_RE). */
const FIELD = /^ ?[-*][ \t]+\*\*(.+?)\*\*[ \t]*:?[ \t]*(.*)$/;
const FACTS_FIELD = /fact|事实/i;
const DONE_FIELD = /^(?:done|completed|已完成)/i;

function runeLen(s: string): number {
    return Array.from(s).length;
}

/** The verbatim values of a line: `code spans` and quoted text. */
export function hardTokens(line: string): string[] {
    const out: string[] = [];
    for (const re of [/`([^`\n]+)`/g, /"([^"\n]+)"/g, /“([^”\n]+)”/g, /「([^」\n]+)」/g]) {
        for (const m of line.matchAll(re)) {
            const t = trimSpaces(m[1]);
            if (runeLen(t) >= 2) out.push(t);
        }
    }
    return out;
}

/**
 * The identifiers in a fact line: its `code` spans, and its ASCII words of 4+
 * characters with a digit or a slash (paths, ids, build numbers, timestamps).
 * Shared between compaction-checkpoint.ts and active-work.ts.
 */
export function factAtoms(needle: string): string[] {
    const atoms: string[] = [];
    for (const m of needle.matchAll(/`([^`\n]+)`/g)) atoms.push(m[1]);
    for (const m of needle.replace(/`[^`\n]+`/g, ' ').matchAll(/[!-~]+/g)) {
        const word = m[0].replace(/^[("'[{<]+/, '').replace(/[)"'\]}>,.;:!?]+$/, '');
        if (word.length >= 4 && /[0-9/]/.test(word)) atoms.push(word);
    }
    return atoms;
}

/** A 7-40 char hex commit hash containing both digits and hex letters (a-f). */
const HEX_HASH = /^[0-9a-f]{7,40}$/i;

function isHexHash(s: string): boolean {
    return HEX_HASH.test(s) && /[0-9]/.test(s) && /[a-f]/i.test(s);
}

/** An identifier with its digit runs collapsed: `MAS-4471-2201` → `mas-0-0`. A newer value of the same thing has the same shape. */
export const shapeOf = (s: string): string => s.toLowerCase().replace(/\d+/g, '0');

const CODE_SPAN = /`[^`\n]+`/g;
const PATH_OR_URL = /https?:\/\/[^ \t\r\n\f\v`'"<>)\]）」,，。；;]+|(?:~|\/[A-Za-z0-9._@-]+)\/[A-Za-z0-9._/+@-]+/g;
// Use RE2-compatible non-identifier boundaries ([^A-Za-z0-9_/-]) instead of \b so
// bare branch/worktree names like `fix/closed-tab` or `alma-merged-view` never match.
const OPEN_FACT_RE =
    /(?:^|[^A-Za-z0-9_/-])(?:still|pending|waiting|blocked|in progress|unmerged|not yet|not (?:merged|deployed|released|switched|verified|tested|done|finished|closed|resolved|fixed)|unverified|unchecked|queued|running|wip)(?:$|[^A-Za-z0-9_/-])|仍|还在|还没|还未|还差|尚未|未完成|未核|未合|未上线|未发|未关|待(?:验证|合并|发布|上线|确认|审|处理|修|做)|等待|阻塞|排队|进行中/i;
const NO_LONGER_RE = /(?:^|[^A-Za-z0-9_/-])no longer(?:$|[^A-Za-z0-9_/-])|不再/i;
const RETIRED_FACT_RE =
    /(?:^|[^A-Za-z0-9_/-])(?:merged|shipped|released|landed|closed|completed?|finished|resolved|retired|superseded|replaced|obsolete|removed|deleted|archived|deprecated|abandoned|cancelled|canceled|done|pushed to main|cherry-picked)(?:$|[^A-Za-z0-9_/-])|已(?:经)?(?:合并|合入|完成|关闭|发布|上线|删除|移除|清理|归档|废弃|淘汰|取代|替代|替换|取消|推[送]?到?[ \t]*main|解决)|(?:合并|合入|完成|关闭|发布|上线|删除|移除|清理|废弃)了|已合|已关|已删|已废|已过[期时]|过期|作废|✅|✓/i;
const TRANSCRIPT_TOOL_LINE = /^(?:call:|result:|error:|\[Tool:|\[Message sent-at)/;
const PR_REF = /^#[0-9]{2,}$/;
const PR_REF_SCAN = /#[0-9]{2,}/g;

/** Prose of a fact line with code spans, URLs and paths stripped so branch/worktree names like `wt/alma-closed-tab` never match status words. */
function factProse(line: string): string {
    return line.replace(CODE_SPAN, ' ').replace(PATH_OR_URL, ' ');
}

/** Whether a line explicitly marks work as still open/in-progress. */
export function isOpenFactLine(line: string): boolean {
    const prose = factProse(line);
    return OPEN_FACT_RE.test(prose) && !NO_LONGER_RE.test(prose);
}

/** Whether a line marks its item as finished, merged, closed, superseded or retired (and not still open). */
export function isFinishedFactLine(line: string): boolean {
    const prose = factProse(line);
    if (OPEN_FACT_RE.test(prose) && !NO_LONGER_RE.test(prose)) return false;
    return RETIRED_FACT_RE.test(prose);
}

function isRetirableToken(token: string): boolean {
    return looksLikeHandle(token) || PR_REF.test(token);
}

/** Handle tokens of a fact line (code spans, paths/ids, and `#123` PR numbers) eligible for retirement matching. */
export function retirementTokens(line: string): string[] {
    let body = trimSpaces(line.replace(LIST_BULLET, ''));
    if (body.length >= 2 && body.startsWith('`') && body.endsWith('`')) body = trimSpaces(body.slice(1, -1));
    const seen = new Set<string>();
    const out: string[] = [];
    for (const a of factAtoms(body)) {
        if (isRetirableToken(a) && !seen.has(a)) {
            seen.add(a);
            out.push(a);
        }
    }
    for (const m of body.matchAll(PR_REF_SCAN)) {
        const ref = m[0];
        const at = m.index ?? 0;
        const before = at > 0 ? body[at - 1] : '';
        const after = at + ref.length < body.length ? body[at + ref.length] : '';
        if ((before && /[A-Za-z0-9_]/.test(before)) || (after && /[A-Za-z0-9_]/.test(after))) continue;
        if (!seen.has(ref)) {
            seen.add(ref);
            out.push(ref);
        }
    }
    return out;
}

/**
 * Non-tool, non-reminder lines of `transcript` (skipping `<persisted-active-work>`
 * and `<system-reminder>` blocks so injected carry-over and tool outputs like
 * file reads never falsely retire a live handle).
 */
function transcriptNarrativeLines(transcript: string): string[] {
    const out: string[] = [];
    let skipTag: '' | 'persisted' | 'reminder' = '';
    for (const raw of transcript.split('\n')) {
        const line = trimSpaces(raw);
        if (skipTag === 'persisted') {
            if (line.includes('</persisted-active-work>')) skipTag = '';
            continue;
        }
        if (skipTag === 'reminder') {
            if (line.includes('</system-reminder>')) skipTag = '';
            continue;
        }
        if (line.includes('<persisted-active-work>')) {
            if (!line.includes('</persisted-active-work>')) skipTag = 'persisted';
            continue;
        }
        if (line.includes('<system-reminder>')) {
            if (!line.includes('</system-reminder>')) skipTag = 'reminder';
            continue;
        }
        if (!line || TRANSCRIPT_TOOL_LINE.test(line)) continue;
        out.push(line);
    }
    return out;
}

function isTokenBoundaryChar(ch: string): boolean {
    return /[A-Za-z0-9_/-]/.test(ch);
}

/** Whether `text` mentions `token` on non-identifier boundaries (so `#12` never matches `#1234`, `w1:p2` never matches `w1:p20`). */
function containsToken(text: string, token: string): boolean {
    if (!token) return false;
    for (let at = text.indexOf(token); at >= 0; at = text.indexOf(token, at + 1)) {
        const before = at > 0 ? text[at - 1] : '';
        const after = at + token.length < text.length ? text[at + token.length] : '';
        const nextAfter = at + token.length + 1 < text.length ? text[at + token.length + 1] : '';
        if (before && isTokenBoundaryChar(before)) continue;
        if (after && isTokenBoundaryChar(after)) continue;
        if (after === '.' && nextAfter && /[A-Za-z0-9]/.test(nextAfter)) continue;
        return true;
    }
    return false;
}

/**
 * Whether a previous fact line's missing handle tokens were retired either in
 * the new summary's Done section or in their latest narrative mention in
 * `transcript`. A supporting commit hash (`<hex>`) on a retired PR/branch line
 * retires alongside its primary handle, while independent open handles (e.g. a
 * second unmerged worktree on the same line) keep the line alive.
 */
export function isRetiredInDoneOrTranscript(line: string, doneLines: string[], summary: string, transcript: string | null | undefined): boolean {
    const rTokens = retirementTokens(line);
    if (!rTokens.length) return false;
    const missing = rTokens.filter(t => !containsToken(summary, t));
    if (!missing.length) return false;
    const narrative = transcript ? transcriptNarrativeLines(transcript) : [];
    if (!doneLines.length && !narrative.length) return false;

    const retiredToken = (token: string): boolean => {
        for (const dl of doneLines) {
            if (containsToken(dl, token) && !isOpenFactLine(dl)) return true;
        }
        for (let i = narrative.length - 1; i >= 0; i--) {
            if (containsToken(narrative[i], token)) return isFinishedFactLine(narrative[i]);
        }
        return false;
    };

    const retiredSet = new Set<string>();
    for (const t of missing) {
        if (retiredToken(t)) retiredSet.add(t);
    }
    if (!retiredSet.size) return false;

    const hasRetiredPrimary = Array.from(retiredSet).some(t => !isHexHash(t));
    return missing.every(t => retiredSet.has(t) || (isHexHash(t) && hasRetiredPrimary));
}

/**
 * Whether `now`, a line under the label of `old`, updates it: each value
 * `old` names that `now` lacks has a newer one of its shape in `now`
 * (`0.4.1285` → `0.4.1289`, or a new git commit hash under the same label).
 * "- Worktrees: `~/dev/wt/alma-voice-fix`" does not update
 * "- Worktrees: `~/dev/wt/alma-ticket-export`": that worktree is another one,
 * and the first is still open.
 */
export function updatesValues(oldValues: string[], nowValues: string[]): boolean {
    const lost = oldValues.filter(v => !nowValues.includes(v));
    return lost.every(v => nowValues.some(n => !oldValues.includes(n) && (shapeOf(n) === shapeOf(v) || (isHexHash(n) && isHexHash(v)))));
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

/** Where a named field of an Active work body is: its field line and the end of its sub-lines. */
function namedField(body: string[], match: RegExp): { at: number; end: number } | null {
    const at = body.findIndex(line => {
        const m = FIELD.exec(line);
        return m !== null && match.test(trimSpaces(m[1].replace(/:$/, '')));
    });
    if (at < 0) return null;
    let end = at + 1;
    while (end < body.length && !FIELD.exec(body[end]) && !/^#{1,3}[ \t]/.test(body[end])) end++;
    while (end > at + 1 && trimSpaces(body[end - 1]) === '') end--;
    return { at, end };
}

/** Where the Hard facts field of an Active work body is: its field line and the end of its sub-lines. */
function factsField(body: string[]): { at: number; end: number } | null {
    return namedField(body, FACTS_FIELD);
}

/** Text of the open-work fields in an Active work body (everything except Done and Hard facts). */
function activeOpenWorkText(body: string[]): string {
    const out: string[] = [];
    let skip = false;
    for (const line of body) {
        const m = FIELD.exec(line);
        if (m) {
            const label = trimSpaces(m[1].replace(/:$/, ''));
            skip = FACTS_FIELD.test(label) || DONE_FIELD.test(label);
        }
        if (!skip) out.push(line);
    }
    return out.join('\n');
}

/** The lines of the Done field inside an Active work body (inline value and bullets). */
function doneFieldLines(body: string[]): string[] {
    const f = namedField(body, DONE_FIELD);
    if (!f) return [];
    const out: string[] = [];
    const inline = trimSpaces(FIELD.exec(body[f.at])![2]);
    if (inline && !NONE.test(inline)) out.push(inline);
    for (const line of body.slice(f.at + 1, f.end)) {
        const t = trimSpaces(line);
        if (t && !NONE.test(t)) out.push(t);
    }
    return out;
}

/**
 * Text of `summary` with any `Active work` -> `Done` field removed: used by
 * the gap pass when scanning `previousSummary` so already-completed Done items
 * from earlier rounds are not re-audited into `Hard facts`.
 */
export function stripActiveWorkDone(text: string): string {
    if (!text) return text;
    const lines = text.split('\n');
    const out: string[] = [];
    let inActive = false;
    let inDone = false;
    for (const raw of lines) {
        const line = raw.replace(/\r$/, '');
        if (/^##[ \t]+/.test(line)) {
            const title = trimSpaces(line.replace(/^##[ \t]+/, ''));
            inActive = sectionIndex(title) === ACTIVE_WORK;
            inDone = false;
            out.push(raw);
            continue;
        }
        if (inActive) {
            const m = FIELD.exec(line);
            if (m) {
                const label = trimSpaces(m[1].replace(/:$/, ''));
                inDone = DONE_FIELD.test(label);
                if (inDone) continue;
            } else if (/^#{1,3}[ \t]/.test(line)) {
                inDone = false;
            }
            if (inDone) continue;
        }
        out.push(raw);
    }
    return out.join('\n');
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
 * Lines of `prev` missing from `summary` and not updated:
 * - Standard single-label update (`was.has(label) && now.has(label)`): when the
 *   old line names identifiers, the new one has a newer value of each it lost
 *   (`updatesValues`).
 * - Multi-line consolidation (`!was.has(label) && now.has(label)`): when `prev`
 *   accumulated 2+ lines under the same label (e.g. historical PR/commit lines)
 *   and `current` consolidated them to 1 line with a brand-new matching-shape
 *   value (not already in `prev` under that label), non-open stale lines are
 *   superseded instead of becoming permanently un-updatable.
 */
function dropped(
    prev: string[],
    current: string[],
    summary: string,
    tokensOf: (line: string) => string[],
    opts?: { skipFinished?: boolean; doneLines?: string[]; liveSummary?: string; transcript?: string | null; isRule?: boolean }
): string[] {
    const was = singleLabels(prev);
    const now = singleLabels(current);
    const nowByLabel = new Map<string, string[]>();
    for (const line of current) {
        const label = labelOf(line);
        if (!label) continue;
        let list = nowByLabel.get(label);
        if (!list) {
            list = [];
            nowByLabel.set(label, list);
        }
        list.push(line);
    }
    const prevTokensByLabel = new Map<string, Set<string>>();
    for (const line of prev) {
        const label = labelOf(line);
        if (!label) continue;
        let set = prevTokensByLabel.get(label);
        if (!set) {
            set = new Set();
            prevTokensByLabel.set(label, set);
        }
        for (const t of hardTokens(line)) set.add(t);
    }
    // For multi-line consolidation under a label: if `current` has exactly one
    // line introducing brand-new identifier(s) (not in `prev` under that label)
    // and any other line in `current` under that label is explicitly open (e.g.
    // carried over from a previous idempotent pass), that single brand-new line
    // can supersede non-open stale lines of matching shape.
    const consolidatedByLabel = new Map<string, string[]>();
    if (!opts?.isRule) {
        for (const [label, lines] of nowByLabel) {
            if (was.has(label)) continue;
            const priorSet = prevTokensByLabel.get(label);
            if (!priorSet) continue;
            let brandNew: string[] | null = null;
            let valid = true;
            for (const curLine of lines) {
                const curHard = hardTokens(curLine);
                if (curHard.some(n => !priorSet.has(n))) {
                    if (brandNew) {
                        valid = false;
                        break;
                    }
                    brandNew = curHard;
                } else if (!isOpenFactLine(curLine)) {
                    valid = false;
                    break;
                }
            }
            if (valid && brandNew) consolidatedByLabel.set(label, brandNew);
        }
    }
    return prev.filter(line => {
        const tokens = tokensOf(line);
        if (!tokens.length || tokens.every(t => summary.includes(t))) return false;
        if (opts?.skipFinished) {
            if (isFinishedFactLine(line)) return false;
            if (isRetiredInDoneOrTranscript(line, opts.doneLines ?? [], opts.liveSummary ?? summary, opts.transcript)) return false;
        }
        if (opts?.isRule && ruleCoveredByAny(line, current)) return false;
        if (!opts?.isRule && factCoveredByAny(line, current)) return false;
        const label = labelOf(line);
        if (!label) return true;
        const hard = hardTokens(line);
        if (was.has(label) && now.has(label)) {
            const nowHard = hardTokens(nowByLabel.get(label)![0]);
            return hard.length > 0 && !updatesValues(hard, nowHard);
        }
        if (opts?.isRule || isOpenFactLine(line) || !hard.length) return true;
        const consolidated = consolidatedByLabel.get(label);
        return !(consolidated && updatesValues(hard, consolidated));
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

const RULE_DATE_TAIL = /[ \t]*[(（](?:date unknown|[0-9]{4}-[0-9]{2}-[0-9]{2}[^)）]*)[)）]/gi;
const RULE_NORM_STRIP = /[ \t\r\n"'“”「」`.,;:!?，。；：！？、—–-]+/g;
const RULE_UNIT_RE = /[a-z0-9][a-z0-9._/-]+|\p{Script=Han}/gu;
const ASCII_UNIT_RE = /^[a-z0-9]/;
const RULE_NEGATION_RE =
    /(?:^|[^A-Za-z0-9_/-])(?:never|not|no|don't|do not|avoid|stop|without|forbid|ban)(?:$|[^A-Za-z0-9_/-])|不要|不用|不必|无需|不许|不能|不准|禁止|不再|千万别|(?:^|[^特区分差告类识级个性])别(?:[^人的处]|$)|勿/i;
const RULE_STOPWORDS = new Set([
    'the',
    'and',
    'for',
    'with',
    'that',
    'this',
    'from',
    'into',
    'onto',
    'over',
    'under',
    'use',
    'are',
    'all',
    'any',
    'but',
    'can',
    'our',
    'you',
    'your',
    'its',
]);

function normalizeRuleText(line: string): string {
    return trimSpaces(line.replace(BULLET, '')).replace(RULE_DATE_TAIL, '').replace(RULE_NORM_STRIP, '').toLowerCase();
}

function ruleUnits(line: string): Set<string> {
    const cleaned = trimSpaces(line.replace(BULLET, '')).replace(RULE_DATE_TAIL, '').toLowerCase();
    const out = new Set<string>();
    for (const m of cleaned.matchAll(RULE_UNIT_RE)) out.add(m[0]);
    return out;
}

function backtickSpans(line: string): string[] {
    const out: string[] = [];
    for (const m of line.matchAll(/`([^`\n]+)`/g)) {
        const t = trimSpaces(m[1]);
        if (t) out.push(t);
    }
    return out;
}

function quoteKeyOf(line: string): string {
    const m = QUOTE_BULLET.exec(line);
    return m ? trimSpaces(m[1] ?? m[2] ?? m[3]) : '';
}

/** Whether `candidate` duplicates or is substantially covered by an existing Constraints line. */
export function ruleCoveredByAny(candidate: string, existing: string[]): boolean {
    const candTrim = trimSpaces(candidate);
    const candNorm = normalizeRuleText(candidate);
    const candQuote = quoteKeyOf(candidate);
    const candUnits = ruleUnits(candidate);
    const candSpans = backtickSpans(candidate);
    const candNeg = RULE_NEGATION_RE.test(candidate);
    for (const raw of existing) {
        if (!BULLET.test(raw)) continue;
        if (trimSpaces(raw) === candTrim) return true;
        if (candNorm && candNorm === normalizeRuleText(raw)) return true;
        if (candQuote && candQuote === quoteKeyOf(raw)) return true;
        if (candUnits.size < 4) continue;
        if (candNeg !== RULE_NEGATION_RE.test(raw)) continue;
        if (!candSpans.every(s => raw.includes(s))) continue;
        const have = ruleUnits(raw);
        let hit = 0;
        let asciiMissing = false;
        for (const u of candUnits) {
            if (have.has(u)) {
                hit++;
            } else if (ASCII_UNIT_RE.test(u) && !RULE_STOPWORDS.has(u)) {
                asciiMissing = true;
                break;
            }
        }
        if (!asciiMissing && hit * 5 >= candUnits.size * 4) return true;
    }
    return false;
}

function normalizeFactText(line: string): string {
    let body = trimSpaces(line.replace(LIST_BULLET, ''));
    if (body.length >= 2 && body.startsWith('`') && body.endsWith('`')) body = trimSpaces(body.slice(1, -1));
    return body
        .replace(/`/g, '')
        .replace(/：/g, ':')
        .replace(/[ \t]+/g, ' ')
        .toLowerCase();
}

function dedupeAtoms(line: string): string[] {
    let body = trimSpaces(line.replace(LIST_BULLET, ''));
    if (body.length >= 2 && body.startsWith('`') && body.endsWith('`')) body = trimSpaces(body.slice(1, -1));
    return factAtoms(body).filter(a => runeLen(a) >= 2);
}

function isAtomBoundaryChar(ch: string): boolean {
    return /[A-Za-z0-9_-]/.test(ch);
}

/**
 * Whether `text` carries `atom` on word/identifier boundaries (allowing `/` and
 * `:` so `12345678` matches `.../runs/12345678` and `23017` matches
 * `127.0.0.1:23017`, while `w1:p2` never matches `w1:p20` and `#12` never
 * matches `#1234`).
 */
function containsAtom(text: string, atom: string): boolean {
    if (!atom) return false;
    for (let at = text.indexOf(atom); at >= 0; at = text.indexOf(atom, at + 1)) {
        const before = at > 0 ? text[at - 1] : '';
        const after = at + atom.length < text.length ? text[at + atom.length] : '';
        const nextAfter = at + atom.length + 1 < text.length ? text[at + atom.length + 1] : '';
        if (before && isAtomBoundaryChar(before)) continue;
        if (after && isAtomBoundaryChar(after)) continue;
        if (after === '.' && nextAfter && /[A-Za-z0-9]/.test(nextAfter)) continue;
        return true;
    }
    return false;
}

/** Whether `candidate` duplicates an existing Hard facts line (same normalized text or every handle atom already present). */
export function factCoveredByAny(candidate: string, existing: string[]): boolean {
    const candBody = trimSpaces(candidate.replace(LIST_BULLET, ''));
    const candNorm = normalizeFactText(candidate);
    const atoms = dedupeAtoms(candidate);
    let joined = '';
    for (const raw of existing) {
        const body = trimSpaces(raw.replace(LIST_BULLET, ''));
        if (body === candBody) return true;
        if (candNorm && candNorm === normalizeFactText(raw)) return true;
        joined += `${body}\n`;
    }
    return atoms.length > 0 && atoms.every(a => containsAtom(joined, a));
}

export function isPinnedFact(line: string, openWorkText: string): boolean {
    if (isOpenFactLine(line)) return true;
    if (!openWorkText) return false;
    const atoms = dedupeAtoms(line);
    return atoms.some(a => containsAtom(openWorkText, a));
}

export function lineBudgetLen(line: string): number {
    return runeLen(trimSpaces(line));
}

function trimByPriority(lines: string[], tiers: number[], maxLines: number, maxChars: number): string[] {
    let totalChars = 0;
    for (const l of lines) totalChars += lineBudgetLen(l);
    if (lines.length <= maxLines && totalChars <= maxChars) return lines;
    const drop = new Set<number>();
    let keptCount = lines.length;
    for (const tier of [0, 1, 2]) {
        for (let i = 0; i < lines.length && (keptCount > maxLines || totalChars > maxChars); i++) {
            if (tiers[i] !== tier || drop.has(i) || keptCount <= 1) continue;
            drop.add(i);
            keptCount--;
            totalChars -= lineBudgetLen(lines[i]);
        }
    }
    return lines.filter((_, i) => !drop.has(i));
}

/** Deduplicate and cap existing Constraints bullets, dropping non-standing/oldest excess first. */
function boundConstraintsBody(body: string[]): string[] {
    if (isNone(body) || !body.length) return body;
    const keptBullets: string[] = [];
    const nonBullets: Array<{ at: number; line: string }> = [];
    for (const line of body) {
        if (!BULLET.test(line)) {
            nonBullets.push({ at: keptBullets.length, line });
            continue;
        }
        if (ruleCoveredByAny(line, keptBullets)) continue;
        keptBullets.push(line);
    }
    const tiers = keptBullets.map(l => (ruleLike(l) ? 1 : 0));
    const bounded = trimByPriority(keptBullets, tiers, MAX_CONSTRAINTS_LINES, MAX_CONSTRAINTS_CHARS);
    if (bounded.length === keptBullets.length && nonBullets.length === 0 && keptBullets.length === body.length) return body;
    if (!nonBullets.length) return bounded;
    const out: string[] = [];
    let bi = 0;
    for (const nb of nonBullets) {
        while (bi < bounded.length && bi < nb.at) out.push(bounded[bi++]);
        out.push(nb.line);
    }
    while (bi < bounded.length) out.push(bounded[bi++]);
    return trimBlankLines(out);
}

/** Deduplicate and cap existing Hard facts lines inside Active work, keeping pinned/active/newest items. */
export function boundFactLines(lines: string[], openWorkText: string, maxLines = MAX_HARD_FACTS_LINES, maxChars = MAX_HARD_FACTS_CHARS): string[] {
    const deduped: string[] = [];
    for (const line of lines) {
        if (factCoveredByAny(line, deduped)) continue;
        deduped.push(line);
    }
    const tiers = deduped.map(l => (isFinishedFactLine(l) ? 0 : isPinnedFact(l, openWorkText) ? 2 : 1));
    return trimByPriority(deduped, tiers, maxLines, maxChars);
}

function rewriteFactsField(body: string[], keptFacts: string[]): string[] {
    const f = factsField(body);
    if (!f) return body;
    const m = FIELD.exec(body[f.at])!;
    const label = m[1].replace(/:$/, '');
    if (!keptFacts.length) {
        return [...body.slice(0, f.at), `- **${label}:** None`, ...body.slice(f.end)];
    }
    const subLines = keptFacts.map(line => (BULLET.test(line) ? (indentOf(line) >= 2 ? line : `  ${trimSpaces(line)}`) : `  - ${trimSpaces(line)}`));
    return [...body.slice(0, f.at), `- **${label}:**`, ...subLines, ...body.slice(f.end)];
}

/** Deduplicate and bound the Hard facts field inside an Active work body, touching it only when changed. */
function boundActiveWorkFacts(body: string[]): string[] {
    if (isNone(body) || !body.length) return body;
    const current = factLines(body);
    if (!current.length) return body;
    const openWorkText = activeOpenWorkText(body);
    const bounded = boundFactLines(current, openWorkText);
    if (bounded.length === current.length && bounded.every((l, i) => l === current[i])) return body;
    return rewriteFactsField(body, bounded);
}

/** Select candidates that fit within remaining `(maxLines, maxChars)`, prioritizing higher `tier` first while keeping relative order. */
export function fitCandidatesToBudget(
    existingCount: number,
    existingChars: number,
    candidates: string[],
    tiers: number[],
    maxLines: number,
    maxChars: number
): string[] {
    const chosen = new Set<number>();
    let count = existingCount;
    let chars = existingChars;
    for (const tier of [2, 1, 0]) {
        for (let i = 0; i < candidates.length; i++) {
            if (tiers[i] !== tier || chosen.has(i)) continue;
            const len = lineBudgetLen(candidates[i]);
            if (count + 1 > maxLines || chars + len > maxChars) continue;
            chosen.add(i);
            count++;
            chars += len;
        }
    }
    return candidates.filter((_, i) => chosen.has(i));
}

/** `lines` ("- …") appended to Constraints, its "None" replaced; duplicates and lines exceeding the cap are skipped. The count added. */
function addRules(bodies: string[][], lines: string[]): number {
    const existing = isNone(bodies[CONSTRAINTS]) ? [] : [...bodies[CONSTRAINTS]];
    const unique: string[] = [];
    for (const raw of lines) {
        const line = raw.replace(/[ \t\r]+$/, '');
        if (!line || ruleCoveredByAny(line, existing) || ruleCoveredByAny(line, unique)) continue;
        unique.push(line);
    }
    if (!unique.length) return 0;
    const curBullets = existing.filter(l => BULLET.test(l));
    let curChars = 0;
    for (const l of curBullets) curChars += lineBudgetLen(l);
    const tiers = unique.map(l => (ruleLike(l) ? 1 : 0));
    const fitting = fitCandidatesToBudget(curBullets.length, curChars, unique, tiers, MAX_CONSTRAINTS_LINES, MAX_CONSTRAINTS_CHARS);
    if (!fitting.length) return 0;
    if (isNone(bodies[CONSTRAINTS])) bodies[CONSTRAINTS] = [];
    bodies[CONSTRAINTS].push(...fitting);
    return fitting.length;
}

/**
 * `values` appended under Active work's Hard facts field (made when missing);
 * duplicates and lines exceeding the cap are skipped. The count added.
 */
function addFacts(bodies: string[][], values: string[]): number {
    let body = isNone(bodies[ACTIVE_WORK]) ? [] : bodies[ACTIVE_WORK];
    const existingFacts = factLines(body);
    const openWorkText = activeOpenWorkText(body);
    const existingBullets = existingFacts.map(l => trimSpaces(l.replace(BULLET, '')));
    const unique: string[] = [];
    for (const raw of values) {
        const v = trimSpaces(raw);
        if (!v) continue;
        const asBullet = `- ${v}`;
        if (
            existingBullets.includes(v) ||
            factCoveredByAny(asBullet, existingFacts) ||
            factCoveredByAny(
                asBullet,
                unique.map(u => `- ${u}`)
            )
        )
            continue;
        unique.push(v);
    }
    if (!unique.length) return 0;
    let curChars = 0;
    for (const l of existingFacts) curChars += lineBudgetLen(l);
    const formatted = unique.map(v => `  - ${v}`);
    const tiers = formatted.map(l => (isPinnedFact(l, openWorkText) ? 2 : 1));
    const fitting = fitCandidatesToBudget(existingFacts.length, curChars, formatted, tiers, MAX_HARD_FACTS_LINES, MAX_HARD_FACTS_CHARS);
    if (!fitting.length) return 0;
    const f = factsField(body);
    if (!f) {
        body = [...body, `- **${FACTS_LABEL}:**`, ...fitting];
    } else {
        const m = FIELD.exec(body[f.at])!;
        const inline = trimSpaces(m[2]);
        const head = inline && !NONE.test(inline) ? [`- **${m[1].replace(/:$/, '')}:**`, `  - ${inline}`] : [`- **${m[1].replace(/:$/, '')}:**`];
        body = [...body.slice(0, f.at), ...head, ...body.slice(f.at + 1, f.end), ...fitting, ...body.slice(f.end)];
    }
    bodies[ACTIVE_WORK] = body;
    return fitting.length;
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
        const keep = (ruleLike(key) && at.find(a => a.i === CONSTRAINTS)) || at.find(a => a.fact) || at.find(a => a.i !== CONSTRAINTS) || at[0];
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

function renderCheckpoint(preamble: string[], bodies: string[][]): string {
    const out: string[] = [];
    const cleanPreamble = trimBlankLines(preamble);
    if (cleanPreamble.length) out.push(cleanPreamble.join('\n'));
    SUMMARY_SECTIONS.forEach((name, i) => {
        const body = bodies[i].length ? bodies[i] : ['None'];
        out.push(`## ${name}\n${body.join('\n')}`);
    });
    return out.join('\n\n');
}

/**
 * The summary in its fixed shape, with the previous summary's lost hard facts
 * put back (`restored` counts them) and `extra` (the gap pass's kept items,
 * compaction-gaps.ts) added: facts under Hard facts, rules under Constraints.
 * Finished/retired facts are not resurrected, near-duplicates are consolidated,
 * and both Constraints and Hard facts stay strictly bounded.
 */
export function finalizeSummary(
    summary: string,
    previousSummary: string | null,
    extra?: { facts: string[]; rules: string[] },
    transcript?: string | null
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

    bodies[CONSTRAINTS] = boundConstraintsBody(bodies[CONSTRAINTS]);
    bodies[ACTIVE_WORK] = boundActiveWorkFacts(bodies[ACTIVE_WORK]);

    let restored = 0;
    if (previousSummary) {
        const prev: string[][] = SUMMARY_SECTIONS.map(() => []);
        for (const s of parseSections(previousSummary).sections) {
            const i = sectionIndex(s.title);
            if (i >= 0) prev[i].push(...s.lines);
        }

        const currentText = [...parsed.preamble, ...bodies.flat(), ...others.flatMap(s => s.lines)].join('\n');

        const lostRules = dropped(
            prev[CONSTRAINTS].filter(line => BULLET.test(line) && keepsRule(line)),
            bodies[CONSTRAINTS],
            currentText,
            hardTokens,
            { isRule: true }
        );
        restored += addRules(bodies, lostRules);

        const currentFacts = factLines(bodies[ACTIVE_WORK]);
        const liveSummary = `${activeOpenWorkText(bodies[ACTIVE_WORK])}\n${currentFacts.join('\n')}`;
        const lostFacts = dropped(factLines(prev[ACTIVE_WORK]), currentFacts, currentText, factTokens, {
            skipFinished: true,
            doneLines: doneFieldLines(bodies[ACTIVE_WORK]),
            liveSummary,
            transcript,
        });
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

    return { summary: renderCheckpoint(parsed.preamble, bodies), restored };
}

/** Split Context lines into logical topic blocks (separated by `### ` headings or blank lines). */
function splitContextBlocks(lines: string[]): string[][] {
    const blocks: string[][] = [];
    let cur: string[] = [];
    const flush = () => {
        const clean = trimBlankLines(cur);
        if (clean.length) blocks.push(clean);
        cur = [];
    };
    for (const line of lines) {
        if (/^###[ \t]/.test(line) || trimSpaces(line) === '') {
            flush();
            if (/^###[ \t]/.test(line)) cur.push(line);
        } else {
            cur.push(line);
        }
    }
    flush();
    return blocks;
}

/**
 * Progressively trims lower-priority and carried-over checkpoint sections
 * (unknown/extra sections -> Context -> Decisions -> Done history ->
 * oldest/non-pinned Hard facts -> oldest/non-standing Constraints) until
 * `fits(candidate)` returns true, preventing summary bloat from triggering
 * destructive 1-turn truncation (Discord: iamguantik). Returns `summary`
 * unchanged if it already fits, has no checkpoint headings, or cannot be made
 * to fit.
 */
export function trimCheckpointToBudget(summary: string, fits: (candidate: string) => boolean): string {
    if (!isCheckpoint(summary) || fits(summary)) return summary;
    const parsed = parseSections(summary);
    const slots = parsed.sections.map(s => ({
        title: s.title,
        kind: sectionIndex(s.title),
        lines: trimBlankLines(s.lines),
    }));
    const preamble = trimBlankLines(parsed.preamble);
    const candidate = () => {
        const out: string[] = [];
        if (preamble.length) out.push(preamble.join('\n'));
        for (const s of slots) {
            if (s.kind < 0) {
                if (!s.lines.length) continue;
                out.push(`## ${s.title}\n${s.lines.join('\n')}`);
            } else {
                const body = s.lines.length ? s.lines : ['None'];
                out.push(`## ${s.title}\n${body.join('\n')}`);
            }
        }
        return out.join('\n\n');
    };

    // 0. Trim non-standard sections (e.g. legacy "## Conversation Summary" after Active work).
    for (const s of slots) {
        if (s.kind >= 0 || !s.lines.length) continue;
        const orig = [...s.lines];
        for (let start = 1; start <= orig.length; start++) {
            s.lines = trimBlankLines(orig.slice(start));
            const next = candidate();
            if (fits(next)) return next;
        }
    }

    // 1. Drop oldest Context topic blocks (archive holds full history), then oldest lines of the last block.
    for (const s of slots) {
        if (s.kind !== CONTEXT || isNone(s.lines) || !s.lines.length) continue;
        const blocks = splitContextBlocks(s.lines);
        for (let start = 1; start < blocks.length; start++) {
            const rest = blocks.slice(start);
            s.lines = rest.flatMap((b, idx) => (idx ? ['', ...b] : b));
            const next = candidate();
            if (fits(next)) return next;
        }
        const lastBlock = blocks[blocks.length - 1];
        if (lastBlock && lastBlock.length > 1) {
            const hasHeading = /^###[ \t]/.test(lastBlock[0]);
            const heading = hasHeading ? [lastBlock[0]] : [];
            const items = hasHeading ? lastBlock.slice(1) : lastBlock;
            for (let start = 1; start < items.length; start++) {
                s.lines = [...heading, ...items.slice(start)];
                const next = candidate();
                if (fits(next)) return next;
            }
        }
        if (!isNone(s.lines)) {
            s.lines = ['None'];
            const next = candidate();
            if (fits(next)) return next;
        }
    }

    // 2. Drop oldest Decisions bullets.
    for (const s of slots) {
        if (s.kind !== DECISIONS || isNone(s.lines) || !s.lines.length) continue;
        const orig = [...s.lines];
        for (let start = 1; start <= orig.length; start++) {
            const rest = trimBlankLines(orig.slice(start));
            s.lines = rest.length ? rest : ['None'];
            const next = candidate();
            if (fits(next)) return next;
        }
    }

    // 3. Trim older Done history inside Active work.
    for (const s of slots) {
        if (s.kind !== ACTIVE_WORK || isNone(s.lines) || !s.lines.length) continue;
        const doneField = namedField(s.lines, DONE_FIELD);
        if (!doneField) continue;
        const m = FIELD.exec(s.lines[doneField.at])!;
        const label = m[1].replace(/:$/, '');
        const inline = trimSpaces(m[2]);
        const beforeDone = s.lines.slice(0, doneField.at);
        const afterDone = s.lines.slice(doneField.end);
        const sub = s.lines.slice(doneField.at + 1, doneField.end).filter(l => trimSpaces(l) !== '');
        if (sub.length > 0) {
            for (let start = 1; start <= sub.length; start++) {
                const rest = sub.slice(start);
                s.lines = [...beforeDone, ...(rest.length ? [`- **${label}:**`, ...rest] : [`- **${label}:** None`]), ...afterDone];
                const next = candidate();
                if (fits(next)) return next;
            }
        } else if (inline && !NONE.test(inline)) {
            s.lines = [...beforeDone, `- **${label}:** None`, ...afterDone];
            const next = candidate();
            if (fits(next)) return next;
        }
    }

    // 4. Trim Hard facts (finished -> unpinned oldest -> pinned oldest). Each byte saves 2x (summary + resumeHint).
    for (const s of slots) {
        if (s.kind !== ACTIVE_WORK || isNone(s.lines) || !s.lines.length) continue;
        const facts = factLines(s.lines);
        if (!facts.length) continue;
        const openWorkText = activeOpenWorkText(s.lines);
        const tiers = facts.map(l => (isFinishedFactLine(l) ? 0 : isPinnedFact(l, openWorkText) ? 2 : 1));
        const dropOrder: number[] = [];
        for (const tier of [0, 1, 2]) {
            for (let i = 0; i < facts.length; i++) if (tiers[i] === tier) dropOrder.push(i);
        }
        const droppedIdx = new Set<number>();
        for (const idx of dropOrder) {
            droppedIdx.add(idx);
            const kept = facts.filter((_, i) => !droppedIdx.has(i));
            s.lines = rewriteFactsField(s.lines, kept);
            const next = candidate();
            if (fits(next)) return next;
        }
    }

    // 5. Trim Constraints (non-standing oldest -> standing oldest).
    for (const s of slots) {
        if (s.kind !== CONSTRAINTS || isNone(s.lines) || !s.lines.length) continue;
        const orig = [...s.lines];
        const tiers = orig.map(l => (BULLET.test(l) && ruleLike(l) ? 1 : 0));
        const dropOrder: number[] = [];
        for (const tier of [0, 1]) {
            for (let i = 0; i < orig.length; i++) if (tiers[i] === tier) dropOrder.push(i);
        }
        const droppedIdx = new Set<number>();
        for (const idx of dropOrder) {
            droppedIdx.add(idx);
            const kept = trimBlankLines(orig.filter((_, i) => !droppedIdx.has(i)));
            s.lines = kept.length ? kept : ['None'];
            const next = candidate();
            if (fits(next)) return next;
        }
    }

    return summary;
}

/**
 * Maximum token budget for the checkpoint summary body itself (excluding the
 * archive pointer block and kept messages). Matches SUMMARY_RULES' ~2,500-word
 * upper bound so repeated compactions on huge context windows stay bounded.
 */
export const MAX_CHECKPOINT_TOKENS = 4_000;

/**
 * Token cap for a checkpoint summary body: bounded by MAX_CHECKPOINT_TOKENS on
 * large windows and by 25% of targetTokenLimit on smaller windows (floor 1,500
 * so compact small-window notes are not over-trimmed).
 */
export function checkpointTokenCap(targetTokenLimit?: number): number {
    if (!targetTokenLimit || targetTokenLimit <= 0) return MAX_CHECKPOINT_TOKENS;
    return Math.min(MAX_CHECKPOINT_TOKENS, Math.max(1_500, Math.floor(targetTokenLimit * 0.25)));
}

/**
 * Progressively trim a checkpoint summary body so it stays within
 * `checkpointTokenCap(targetTokenLimit)` and helps the compacted output shrink
 * below `originalTokenCount` (and within `targetTokenLimit` when achievable).
 * Tries the strictest achievable goal first so an impossible total budget
 * (e.g. an unsplit oversized final turn) never wipes Hard facts or Constraints
 * for nothing.
 */
export function trimCheckpointForBudget(
    summary: string,
    opts: {
        bodyTokens: (candidate: string) => number;
        totalTokens: (candidate: string) => number;
        originalTokenCount: number;
        targetTokenLimit?: number;
    }
): string {
    const bodyCap = checkpointTokenCap(opts.targetTokenLimit);
    const target = opts.targetTokenLimit && opts.targetTokenLimit > 0 ? opts.targetTokenLimit : 0;
    const orig = opts.originalTokenCount;

    const curBody = opts.bodyTokens(summary);
    const curTotal = opts.totalTokens(summary);
    if (curBody <= bodyCap && curTotal < orig && (target <= 0 || curTotal <= target)) {
        return summary;
    }

    const okBody = (c: string) => opts.bodyTokens(c) <= bodyCap;
    const okShrink = (c: string) => opts.totalTokens(c) < orig;
    const okTarget = (c: string) => target <= 0 || opts.totalTokens(c) <= target;

    if (target > 0) {
        const strict = trimCheckpointToBudget(summary, c => okBody(c) && okShrink(c) && okTarget(c));
        if (strict !== summary) return strict;
    }
    if (curBody > bodyCap || curTotal >= orig) {
        const shrunk = trimCheckpointToBudget(summary, c => okBody(c) && okShrink(c));
        if (shrunk !== summary) return shrunk;
    }
    if (curBody > bodyCap) {
        return trimCheckpointToBudget(summary, okBody);
    }
    return summary;
}
