import type { DateReferenceRange } from '../../shared/lib/references/dateRange';
import type { ScheduledDateJob } from './scheduledDateSources';

export interface DatedCronRun {
    id: string;
    jobId: string;
    name: string;
    threadId: string | null;
    startedAt: string;
    completedAt: string | null;
    status: 'running' | 'succeeded' | 'failed' | 'unconfirmed';
    resultPreview: string | null;
    error: string | null;
    previewTruncated: boolean;
}

/** Persisted receipts, not calendar-rule projections. Completion means the
 * reminder execution completed, never that the user's underlying work did. */
export function cronDateHistory(raw: unknown, jobs: ScheduledDateJob[], range: DateReferenceRange, cap = 100) {
    const rows: DatedCronRun[] = [];
    const errors: string[] = [];
    if (!Array.isArray(raw)) return { runs: rows, hasMore: false, errors: ['Run history is unavailable or malformed.'] };
    const start = Date.parse(range.startAt);
    const end = Date.parse(range.endAt);
    const jobById = new Map(jobs.map(job => [job.id, job]));
    for (const value of raw) {
        if (!value || typeof value !== 'object') {
            errors.push('Invalid run receipt; date coverage is incomplete.');
            continue;
        }
        const r = value as Record<string, unknown>;
        const began = typeof r.startedAt === 'string' ? Date.parse(r.startedAt) : NaN;
        const finished = typeof r.completedAt === 'string' ? Date.parse(r.completedAt) : NaN;
        if (
            typeof r.id !== 'string' ||
            typeof r.jobId !== 'string' ||
            !Number.isFinite(began) ||
            (r.completedAt !== null && (!Number.isFinite(finished) || finished < began)) ||
            (r.result !== null && typeof r.result !== 'string') ||
            (r.error !== null && typeof r.error !== 'string')
        ) {
            errors.push('Invalid run receipt timestamp or identity; date coverage is incomplete.');
            continue;
        }
        // A run starting last week and finishing this week belongs to both
        // source windows. Do not overwrite startedAt with its completion time.
        if (!((began >= start && began < end) || (finished >= start && finished < end))) continue;
        const job = jobById.get(r.jobId);
        const result = typeof r.result === 'string' ? r.result : null;
        const error = typeof r.error === 'string' ? r.error : null;
        const completedAt = Number.isFinite(finished) ? new Date(finished).toISOString() : null;
        rows.push({
            id: r.id,
            jobId: r.jobId,
            name: job?.name || r.jobId,
            threadId: typeof job?.payload?.threadId === 'string' ? job.payload.threadId : null,
            startedAt: new Date(began).toISOString(),
            completedAt,
            status: error ? 'failed' : !completedAt ? 'running' : result?.trim() ? 'succeeded' : 'unconfirmed',
            resultPreview: result?.slice(0, 500) || null,
            error: error?.slice(0, 1000) || null,
            previewTruncated: (result?.length || 0) > 500 || (error?.length || 0) > 1000,
        });
    }
    rows.sort((a, b) => (b.completedAt || b.startedAt).localeCompare(a.completedAt || a.startedAt));
    return { runs: rows.slice(0, cap), hasMore: rows.length > cap, errors: [...new Set(errors)] };
}
