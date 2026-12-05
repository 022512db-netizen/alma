import { describe, expect, it } from 'vitest';
import { calendarRangeArguments, scheduledDateSources } from './scheduledDateSources';
import { parseDateRangeId } from '../../shared/lib/references/dateRange';

const range = parseDateRangeId('2026-09-14..2026-09-15~Asia/Shanghai')!;
describe('read-only scheduled date sources', () => {
    it('projects recurring occurrences in their original timezone with exclusive end', () => {
        const result = scheduledDateSources(
            [{ id: 'daily', name: 'daily', enabled: true, scheduleType: 'cron', schedule: '0 9 * * *', payload: { timezone: 'Asia/Shanghai' } }],
            range
        );
        expect(result.occurrences).toEqual([
            { id: 'daily', name: 'daily', dueAt: '2026-09-14T01:00:00.000Z', recurring: true, projected: true, threadId: null },
        ]);
        expect(result.errors).toEqual([]);
    });
    it('does not invent interval phase, include disabled jobs, or schedule anything', () => {
        const result = scheduledDateSources(
            [
                { id: 'interval', name: 'interval', enabled: true, scheduleType: 'every', schedule: '5m' },
                { id: 'disabled', name: 'disabled', enabled: false, scheduleType: 'at', schedule: range.startAt },
                { id: 'start', name: 'start', enabled: true, scheduleType: 'at', schedule: range.startAt },
                { id: 'end', name: 'end', enabled: true, scheduleType: 'at', schedule: range.endAt },
            ],
            range
        );
        expect(result.occurrences.map(item => item.id)).toEqual(['start']);
        expect(result.errors[0].id).toBe('interval');
    });
    it('caps dense schedules and reports incomplete coverage', () => {
        const result = scheduledDateSources([{ id: 'dense', name: 'dense', enabled: true, scheduleType: 'cron', schedule: '* * * * * *' }], range, 3);
        expect(result.occurrences).toHaveLength(3);
        expect(result.hasMore).toBe(true);
    });
    it('keeps actual instants across DST and never sends inclusive calendar days', () => {
        const dst = parseDateRangeId('2026-03-08..2026-03-09~America/New_York')!;
        expect(calendarRangeArguments(dst)).toEqual(['events', '--from-at', '2026-03-08T05:00:00.000Z', '--to-at', '2026-03-09T04:00:00.000Z', '--json']);
    });
    it('retains consumed one-shot history without claiming successful completion', () => {
        const result = scheduledDateSources(
            [
                { id: 'consumed', name: 'attempted', enabled: false, scheduleType: 'at', schedule: range.startAt, runCount: 1 },
                { id: 'canceled', name: 'never run', enabled: false, scheduleType: 'at', schedule: range.startAt, runCount: 0 },
            ],
            range
        );
        expect(result.occurrences).toHaveLength(1);
        expect(result.occurrences[0]).toMatchObject({ id: 'consumed', previouslyRun: true, dueAt: range.startAt, projected: false });
        expect(result.occurrences[0]).not.toHaveProperty('completedAt');
    });
    it('projects live interval ticks without using createdAt and excludes the end boundary', () => {
        const start = Date.parse(range.startAt);
        const result = scheduledDateSources(
            [{ id: 'live', name: 'live', enabled: true, scheduleType: 'every', schedule: '6h', createdAt: '2000-01-01T00:00:00Z' }],
            range,
            200,
            () => ({ schedule: '6h', intervalMs: 6 * 3_600_000, nextTickAt: start, observedAt: start - 1 })
        );
        expect(result.occurrences.map(r => r.dueAt)).toEqual([0, 6, 12, 18].map(hour => new Date(start + hour * 3_600_000).toISOString()));
        expect(result.occurrences.every(r => r.projected && r.recurring)).toBe(true);
        expect(result.errors).toEqual([]);
    });
    it('discloses historical gaps and rejects overdue or configuration-mismatched live phases', () => {
        const start = Date.parse(range.startAt);
        const job = { id: 'live', name: 'live', enabled: true, scheduleType: 'every', schedule: '6h' };
        const past = scheduledDateSources([job], range, 2, () => ({
            schedule: '6h',
            intervalMs: 6 * 3_600_000,
            nextTickAt: start + 6 * 3_600_000,
            observedAt: start + 1,
        }));
        expect(past.occurrences).toHaveLength(2);
        expect(past.hasMore).toBe(true);
        expect(past.errors[0].error).toContain('past executions');
        for (const phase of [
            { schedule: '6h', intervalMs: 1000, nextTickAt: start, observedAt: start + 1 },
            { schedule: 'changed', intervalMs: 1000, nextTickAt: start, observedAt: start - 1 },
        ]) {
            const rejected = scheduledDateSources([job], range, 200, () => phase);
            expect(rejected.occurrences).toEqual([]);
            expect(rejected.errors.length).toBeGreaterThan(0);
        }
    });
});
