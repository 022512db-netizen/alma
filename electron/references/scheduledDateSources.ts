import { Cron } from 'croner';
import type { DateReferenceRange } from '../../shared/lib/references/dateRange';
import { readLiveIntervalPhase, type LiveIntervalPhase } from '../services/liveIntervalPhases';

export interface ScheduledDateJob {
    id: string;
    name: string;
    enabled: boolean;
    scheduleType: string;
    schedule: string;
    createdAt?: string;
    runCount?: number;
    payload?: { timezone?: unknown; threadId?: unknown; [key: string]: unknown };
}

/** Read-only projection. Never start timers or mistake projected due times for completion receipts. */
export function scheduledDateSources(
    jobs: ScheduledDateJob[],
    range: DateReferenceRange,
    cap = 200,
    readPhase: (id: string) => LiveIntervalPhase | null = readLiveIntervalPhase
) {
    const start = Date.parse(range.startAt);
    const end = Date.parse(range.endAt);
    const occurrences: Array<{
        id: string;
        name: string;
        dueAt: string;
        recurring: boolean;
        projected: boolean;
        threadId: string | null;
        previouslyRun?: boolean;
    }> = [];
    const errors: Array<{ id: string; error: string }> = [];
    let hasMore = false;
    for (const job of jobs) {
        // Consumed one-shots are disabled intentionally. runCount proves an
        // attempt, not success; keep the history and require the run receipt.
        const previouslyRun = !job.enabled && job.scheduleType === 'at' && (job.runCount || 0) > 0;
        if (!job.enabled && !previouslyRun) continue;
        const add = (time: number, projected: boolean) => {
            if (time < start || time >= end) return true;
            if (occurrences.length >= cap) {
                hasMore = true;
                return false;
            }
            occurrences.push({
                id: job.id,
                name: job.name,
                dueAt: new Date(time).toISOString(),
                recurring: job.scheduleType !== 'at',
                projected,
                threadId: typeof job.payload?.threadId === 'string' ? job.payload.threadId : null,
                ...(previouslyRun ? { previouslyRun: true } : {}),
            });
            return true;
        };
        try {
            if (job.scheduleType === 'at') {
                const time = Date.parse(job.schedule);
                if (!Number.isFinite(time)) throw new Error('One-shot due time is not absolute');
                add(time, false);
            } else if (job.scheduleType === 'cron') {
                // paused=true: parsing/nextRun only, no callback and no scheduled timer.
                const cron = new Cron(job.schedule, {
                    paused: true,
                    timezone: typeof job.payload?.timezone === 'string' ? job.payload.timezone : range.timeZone,
                });
                try {
                    let cursor = new Date(Math.max(start, Date.parse(job.createdAt || range.startAt)) - 1);
                    for (;;) {
                        const next = cron.nextRun(cursor);
                        if (!next || next.getTime() >= end) break;
                        if (!add(next.getTime(), true)) break;
                        cursor = next;
                    }
                } finally {
                    cron.stop();
                }
            } else if (job.scheduleType === 'every') {
                const phase = readPhase(job.id);
                if (
                    !phase ||
                    phase.schedule !== job.schedule ||
                    !Number.isSafeInteger(phase.intervalMs) ||
                    phase.intervalMs <= 0 ||
                    !Number.isFinite(phase.nextTickAt) ||
                    !Number.isFinite(phase.observedAt)
                ) {
                    errors.push({ id: job.id, error: 'No matching live interval phase; no due times inferred from creation time.' });
                    continue;
                }
                if (start < phase.observedAt) {
                    errors.push({ id: job.id, error: 'Live interval projection covers future ticks only; past executions require run receipts.' });
                }
                if (phase.nextTickAt < phase.observedAt) {
                    errors.push({
                        id: job.id,
                        error: 'Interval tick is overdue or the clock changed; await the actual scheduler callback. No future phase inferred.',
                    });
                    continue;
                }
                const first = phase.nextTickAt + Math.max(0, Math.ceil((start - phase.nextTickAt) / phase.intervalMs)) * phase.intervalMs;
                for (let time = first; time < end; time += phase.intervalMs) {
                    if (!add(time, true)) break;
                }
            } else throw new Error('Unknown schedule type');
        } catch (error) {
            errors.push({ id: job.id, error: error instanceof Error ? error.message : String(error) });
        }
        if (hasMore) break;
    }
    return { occurrences: occurrences.sort((a, b) => a.dueAt.localeCompare(b.dueAt)), errors, hasMore };
}

export function calendarRangeArguments(range: DateReferenceRange): string[] {
    return ['events', '--from-at', range.startAt, '--to-at', range.endAt, '--json'];
}
