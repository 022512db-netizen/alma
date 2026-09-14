import type { TimeExpressionClue } from './timeClues';

/** Display an exact clause from the source, never a generated task title. */
export function timeClueExcerpt(clue: Pick<TimeExpressionClue, 'quote' | 'expression'>): string {
    const start = clue.quote.indexOf(clue.expression);
    if (start < 0) return clue.quote.trim();
    const before = clue.quote.slice(0, start);
    const after = clue.quote.slice(start);
    const boundary = Math.max(before.lastIndexOf('；'), before.lastIndexOf(';'), before.lastIndexOf('\n'));
    const end = after.search(/[；;\n]/);
    return (before.slice(boundary + 1) + (end < 0 ? after : after.slice(0, end))).trim();
}

/** Calendar arithmetic for inclusive UI endpoints, independent of host DST. */
export function shiftCalendarDate(date: string, days: number): string {
    const value = new Date(`${date}T00:00:00Z`);
    value.setUTCDate(value.getUTCDate() + days);
    return value.toISOString().slice(0, 10);
}

export function groupTimeClues<T extends Pick<TimeExpressionClue, 'date' | 'time'>>(clues: T[]): Array<{ date: string | null; clues: T[] }> {
    const groups = new Map<string | null, T[]>();
    for (const clue of clues) {
        const group = groups.get(clue.date) || [];
        group.push(clue);
        groups.set(clue.date, group);
    }
    return [...groups]
        .sort(([a], [b]) => (a === null ? 1 : b === null ? -1 : a.localeCompare(b)))
        .map(([date, group]) => ({ date, clues: [...group].sort((a, b) => (a.time || '').localeCompare(b.time || '')) }));
}
