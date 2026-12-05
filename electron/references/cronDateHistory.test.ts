import { describe, expect, it } from 'vitest';
import { cronDateHistory } from './cronDateHistory';
import { parseDateRangeId } from '../../shared/lib/references/dateRange';

const range = parseDateRangeId('2026-09-07..2026-09-14~Asia/Shanghai')!;
const run = { id: 'run', jobId: 'job', startedAt: range.startAt, completedAt: '2026-09-07T01:00:00Z', result: 'reminder delivered', error: null };
const jobs = [{ id: 'job', name: 'Reminder', enabled: false, scheduleType: 'at', schedule: range.startAt, payload: { threadId: 'thread' } }];
describe('date references to actual cron receipts', () => {
    it('retains disabled and deleted jobs, distinguishes outcomes without guessing from runCount', () => {
        const history = cronDateHistory(
            [
                run,
                { ...run, id: 'running', completedAt: null, result: null },
                { ...run, id: 'failed', error: 'Job removed while running', result: null },
                { ...run, id: 'empty', result: null },
                { ...run, id: 'deleted', jobId: 'deleted' },
            ],
            jobs,
            range
        );
        expect(history.runs.find(r => r.id === 'run')).toMatchObject({ status: 'succeeded', threadId: 'thread' });
        expect(history.runs.find(r => r.id === 'running')?.status).toBe('running');
        expect(history.runs.find(r => r.id === 'failed')?.status).toBe('failed');
        expect(history.runs.find(r => r.id === 'empty')?.status).toBe('unconfirmed');
        expect(history.runs.find(r => r.id === 'deleted')).toMatchObject({ name: 'deleted', threadId: null });
    });
    it('uses actual start OR completion dates and excludes the frozen end boundary', () => {
        const history = cronDateHistory(
            [
                { ...run, id: 'old-start', startedAt: '2026-09-01T00:00:00Z' },
                { ...run, id: 'end', startedAt: range.endAt, completedAt: range.endAt },
                { ...run, id: 'past', startedAt: '2026-09-01T00:00:00Z', completedAt: '2026-09-02T00:00:00Z' },
            ],
            jobs,
            range
        );
        expect(history.runs.map(r => r.id)).toEqual(['old-start']);
        expect(history.runs[0].startedAt).toBe('2026-09-01T00:00:00.000Z');
    });
    it('bounds previews and rows and explicitly reports malformed or unavailable history', () => {
        const history = cronDateHistory([run, { ...run, id: 'long', result: 'x'.repeat(600) }, { ...run, startedAt: 'invalid' }], jobs, range, 1);
        expect(history.hasMore).toBe(true);
        expect(history.errors).toHaveLength(1);
        const long = cronDateHistory([{ ...run, result: 'x'.repeat(600) }], jobs, range).runs[0];
        expect(long.resultPreview).toHaveLength(500);
        expect(long.previewTruncated).toBe(true);
        expect(cronDateHistory(null, jobs, range).errors).toHaveLength(1);
    });
});
