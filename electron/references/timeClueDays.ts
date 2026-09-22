import type { DatabaseService } from '../database-sqlite';
import type { DateReferenceRange } from '../../src/lib/references/dateRange';
import { scheduledDateSources, type ScheduledDateJob } from './scheduledDateSources';

const dayMs = 86400000;

function addDays(day: string, n: number): string {
    return new Date(Date.parse(`${day}T00:00:00Z`) + n * dayMs).toISOString().slice(0, 10);
}

/** Every day of [from, to] clipped to the range (end exclusive). */
function spanDays(from: string, to: string, range: DateReferenceRange, into: Set<string>) {
    let day = from < range.startDate ? range.startDate : from;
    const last = to >= range.endDate ? addDays(range.endDate, -1) : to;
    for (let i = 0; day <= last && i < 400; i++, day = addDays(day, 1)) into.add(day);
}

function localDay(time: number, timeZone: string): string {
    const parts = new Intl.DateTimeFormat('en-CA', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(new Date(time));
    return `${parts.find(p => p.type === 'year')!.value}-${parts.find(p => p.type === 'month')!.value}-${parts.find(p => p.type === 'day')!.value}`;
}

/**
 * Which days of a calendar grid carry something: a time clue (the same rows the
 * clue list reads — active path, not incognito, not ignored — plus team posts)
 * or a scheduled task. Presence only; no completion state is claimed.
 */
export function readTimeClueDays(db: DatabaseService, range: DateReferenceRange, jobs: ScheduledDateJob[]) {
    const sqlite = db.getSqlite()!;
    const clueDays = new Set<string>();
    const rows = sqlite
        .prepare(
            `SELECT c.date,c.end_date FROM message_time_clues c JOIN chat_messages m ON m.id=c.message_id JOIN chat_threads t ON t.id=c.thread_id
             WHERE t.is_incognito=0 AND c.ignored=0 AND c.date<? AND COALESCE(c.end_date,c.date)>=?
             AND EXISTS(SELECT 1 FROM json_each(json_extract(t.metadata,'$.activePath')) p WHERE p.value=m.id)`
        )
        .all(range.endDate, range.startDate) as Array<{ date: string; end_date: string | null }>;
    let team: typeof rows = [];
    try {
        team = sqlite
            .prepare('SELECT c.date,c.end_date FROM team_time_clues c WHERE c.ignored=0 AND c.date<? AND COALESCE(c.end_date,c.date)>=?')
            .all(range.endDate, range.startDate) as typeof rows;
    } catch {
        // No team ledger on this install yet.
    }
    for (const row of [...rows, ...team]) spanDays(row.date, row.end_date || row.date, range, clueDays);

    // A job that fires on most days is a rule, not a date: marking every cell
    // green would say nothing. One-shots and sparse schedules (weekly, monthly)
    // are marked on the days they are due.
    const totalDays = Math.round((Date.parse(range.endAt) - Date.parse(range.startAt)) / dayMs);
    const cronDays = new Set<string>();
    for (const job of jobs) {
        const days = new Set(scheduledDateSources([job], range, 500).occurrences.map(o => localDay(Date.parse(o.dueAt), range.timeZone)));
        if (job.scheduleType !== 'at' && days.size > Math.max(7, totalDays / 3)) continue;
        days.forEach(day => cronDays.add(day));
    }
    return { clueDays: [...clueDays].sort(), cronDays: [...cronDays].sort() };
}
