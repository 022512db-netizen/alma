import { naturalDateRange, parseDateRangeId } from './dateRange';
import { extractInlineReferences } from './core';
import { validMessageTimeZone } from '../conversationTime';

export interface TimeExpressionClue {
    expression: string;
    quote: string;
    offset: number;
    date: string | null;
    /** Inclusive last day of a span such as 10月12日至10月14日; null for a single date. */
    endDate: string | null;
    time: string | null;
}

// The offline grammar: what a message yields when no tool model is set up
// (electron/references/timeClueModel.ts reads the same text with the model
// and understands 周一, 大后天, next Friday …). Not a classifier for user
// intent or task completion. Longest alternatives first: 下周五 must not become 下周 + 五. Only
// week-qualified weekdays (上/本/这/下 + 周/星期/礼拜) are covered; a bare 周五 is
// ambiguous and stays out. 周 is not followed by 期 so 周期 never yields a clue.
const dateGrammar =
    '\\d{4}-\\d{2}-\\d{2}|(?:\\d{4}年)?\\d{1,2}月\\d{1,2}[日号]|[上本这下](?:周|星期|礼拜)[一二三四五六日天]|今天|明天|后天|昨天|[上本这下](?:周|星期|礼拜)(?!期)|下个月|明年';
const expressions = new RegExp(
    `(?:${dateGrammar})(?:[ \\t]*(?:上午|下午|晚上|中午|凌晨)?(?:\\d{1,2}:\\d{2}|[零一二三四五六七八九十两\\d]{1,3}[点时](?:半|[零一二三四五六七八九十两\\d]{1,3}分)?))?`,
    'g'
);
const expressionDate = new RegExp(`^(?:${dateGrammar})`);
// Two dated expressions joined by a span connector form one clue covering every day between.
const spanConnector = /^[ \t]*(?:至|到|—|–|-|~|～)[ \t]*$/;
const dayMs = 86400000;
function number(value: string): number {
    if (/^\d+$/.test(value)) return Number(value);
    if (value === '十') return 10;
    const digits = '零一二三四五六七八九';
    const normalized = value.replace(/两/g, '二');
    if (normalized.includes('十')) {
        const [tens, units] = normalized.split('十');
        return (tens ? digits.indexOf(tens) : 1) * 10 + (units ? digits.indexOf(units) : 0);
    }
    return normalized.length === 1 ? digits.indexOf(normalized) : NaN;
}
function clock(value: string): string | null {
    const match =
        /(?:(上午|下午|晚上|中午|凌晨))?(?:(\d{1,2}):(\d{2})|([零一二三四五六七八九十两\d]{1,3})[点时](半|[零一二三四五六七八九十两\d]{1,3}分)?)$/.exec(value);
    if (!match) return null;
    let hour = number(match[2] || match[4]);
    const minute = match[3] ? Number(match[3]) : match[5] === '半' ? 30 : match[5] ? number(match[5].slice(0, -1)) : 0;
    if (match[1] && hour >= 1 && hour <= 12) {
        if (['下午', '晚上', '中午'].includes(match[1]) && hour < 12) hour += 12;
        if (['上午', '凌晨'].includes(match[1]) && hour === 12) hour = 0;
    }
    return hour >= 0 && hour <= 23 && minute >= 0 && minute <= 59 ? `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}` : null;
}
function absoluteDay(value: string): string | null {
    const parsed = new Date(`${value}T00:00:00Z`);
    return Number.isFinite(parsed.getTime()) && parsed.toISOString().slice(0, 10) === value ? value : null;
}

/** The clause around an expression, as the Time clues dialog shows it. */
export function quoteAround(text: string, start: number, length: number): string {
    const before = text.slice(Math.max(0, start - 120), start);
    const boundary = Math.max(before.lastIndexOf('\n'), before.lastIndexOf('。'), before.lastIndexOf('！'), before.lastIndexOf('？'));
    const after = text.slice(start, start + length + 160);
    const end = after.search(/[\n。！？]/);
    return before.slice(boundary + 1) + (end < 0 ? after : after.slice(0, end + 1));
}

/**
 * A materialised `@[label](alma://…)` chip is one thing the user attached,
 * not prose: neither the grammar nor the model may read its label or its URI
 * (a date chip used to yield five clues — 今天, then each ISO day of the label
 * and of the URI). A date chip is exactly one clue for its range; any other
 * chip (a thread whose title happens to carry a date) is none. `scan` is the
 * text with every chip blanked to spaces, offsets preserved.
 */
export function chipTimeClues(text: string): { scan: string; chips: TimeExpressionClue[] } {
    let scan = text;
    const chips: TimeExpressionClue[] = [];
    for (const token of extractInlineReferences(text)) {
        scan = scan.slice(0, token.start) + ' '.repeat(token.end - token.start) + scan.slice(token.end);
        if (token.ref.kind !== 'date') continue;
        const range = parseDateRangeId(token.ref.id);
        if (!range) continue;
        const lastDay = new Date(`${range.endDate}T00:00:00Z`);
        lastDay.setUTCDate(lastDay.getUTCDate() - 1);
        const endDate = lastDay.toISOString().slice(0, 10);
        chips.push({
            expression: token.label,
            date: range.startDate,
            endDate: endDate > range.startDate ? endDate : null,
            time: null,
            offset: token.start,
            quote: quoteAround(text, token.start, token.end - token.start),
        });
    }
    return { scan, chips };
}

/** Frozen against original send time, never the date of viewing a thread. */
export function extractTimeClues(text: string, sentAt: string, timeZone: unknown): { clues: TimeExpressionClue[]; hasMore: boolean } {
    const zone = validMessageTimeZone(timeZone);
    const anchor = new Date(sentAt);
    const today = zone && Number.isFinite(anchor.getTime()) ? naturalDateRange('今天', anchor, zone)?.startDate : undefined;
    const { scan, chips } = chipTimeClues(text);
    const clues: TimeExpressionClue[] = [];
    const done = () => ({ clues: [...clues, ...chips].sort((a, b) => a.offset - b.offset).slice(0, 128), hasMore: clues.length + chips.length > 128 });
    for (const match of scan.matchAll(expressions)) {
        if (clues.length === 128) return { ...done(), hasMore: true };
        const expression = match[0];
        const dateText = expressionDate.exec(expression)![0];
        let date: string | null = null;
        const chineseDate = /^(?:(\d{4})年)?(\d{1,2})月(\d{1,2})[日号]$/.exec(dateText);
        if (chineseDate && (chineseDate[1] || today)) {
            const value = `${chineseDate[1] || today!.slice(0, 4)}-${chineseDate[2].padStart(2, '0')}-${chineseDate[3].padStart(2, '0')}`;
            date = absoluteDay(value);
        } else if (/^\d{4}-/.test(dateText)) date = absoluteDay(dateText);
        else if (today && zone) {
            const base = new Date(`${today}T00:00:00Z`);
            if (dateText === '后天') date = new Date(base.getTime() + 2 * dayMs).toISOString().slice(0, 10);
            else if (dateText === '下个月') date = new Date(Date.UTC(base.getUTCFullYear(), base.getUTCMonth() + 1, 1)).toISOString().slice(0, 10);
            else if (dateText === '明年') date = `${base.getUTCFullYear() + 1}-01-01`;
            else date = naturalDateRange(dateText, anchor, zone)?.startDate || null;
        }
        const start = match.index!;
        const previous = clues[clues.length - 1];
        if (previous && date && previous.date && !previous.endDate && date >= previous.date) {
            const gap = text.slice(previous.offset + previous.expression.length, start);
            if (spanConnector.test(gap)) {
                previous.endDate = date === previous.date ? null : date;
                previous.expression = text.slice(previous.offset, start + expression.length);
                previous.quote = quoteAround(text, previous.offset, previous.expression.length);
                continue;
            }
        }
        clues.push({
            expression,
            date,
            endDate: null,
            time: clock(expression.slice(dateText.length)),
            offset: start,
            quote: quoteAround(text, start, expression.length),
        });
    }
    return done();
}
