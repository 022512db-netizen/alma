import { describe, expect, it } from 'vitest';
import { parseDateRangeId } from '../../shared/lib/references/dateRange';
import { scheduledTimeClues } from './scheduledTimeClues';

const range = parseDateRangeId('2026-09-16..2026-09-17~Asia/Shanghai')!;
const threads = { t1: { title: 'Sprint planning' }, ghost: { title: 'Private', isIncognito: true } };
const lookup = (id: string) => (threads as Record<string, { title: string; isIncognito?: boolean }>)[id];
const job = (over: Record<string, unknown>) => ({
    id: 'j',
    name: 'Standup reminder',
    enabled: true,
    scheduleType: 'at',
    schedule: '2026-09-16T01:30:00Z',
    createdAt: '2026-09-15T00:00:00Z',
    runCount: 0,
    payload: {},
    ...over,
});

describe('scheduledTimeClues', () => {
    it('lists a pending one-shot on its local day with its source conversation', () => {
        expect(scheduledTimeClues([job({ payload: { sourceThreadId: 't1' } })], range, lookup)).toEqual([
            expect.objectContaining({
                id: 'cron:j',
                uri: 'alma://cron/j',
                date: '2026-09-16',
                time: '09:30',
                fired: false,
                threadId: 't1',
                threadTitle: 'Sprint planning',
                threadUri: 'alma://thread/t1',
            }),
        ]);
    });
    it('falls back to the main-mode target thread and drops incognito links', () => {
        expect(scheduledTimeClues([job({ payload: { threadId: 't1' } })], range, lookup)[0].threadId).toBe('t1');
        expect(scheduledTimeClues([job({ payload: { sourceThreadId: 'ghost' } })], range, lookup)[0]).toMatchObject({ threadId: null, threadTitle: null });
        expect(scheduledTimeClues([job({ payload: { sourceThreadId: 'missing' } })], range, lookup)[0].threadId).toBeNull();
    });
    it('keeps a fired one-shot, drops cancelled ones and never projects recurring jobs', () => {
        expect(scheduledTimeClues([job({ enabled: false, runCount: 1 })], range, lookup)[0].fired).toBe(true);
        expect(scheduledTimeClues([job({ enabled: false })], range, lookup)).toEqual([]);
        expect(scheduledTimeClues([job({ scheduleType: 'cron', schedule: '30 9 * * *' })], range, lookup)).toEqual([]);
        expect(scheduledTimeClues([job({ scheduleType: 'every', schedule: '1h' })], range, lookup)).toEqual([]);
    });
    it('leaves out one-shots due outside the range', () => {
        expect(scheduledTimeClues([job({ schedule: '2026-09-17T01:30:00Z' })], range, lookup)).toEqual([]);
        expect(scheduledTimeClues([job({ schedule: '2026-09-15T15:59:00Z' })], range, lookup)).toEqual([]);
        expect(scheduledTimeClues([job({ schedule: '2026-09-15T16:00:00Z' })], range, lookup)[0]).toMatchObject({ date: '2026-09-16', time: '00:00' });
    });
});
