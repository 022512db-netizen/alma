import { Cron } from 'croner';
import { readLiveIntervalPhase, type LiveIntervalPhase } from './liveIntervalPhases';

interface NextRunJob {
    id: string;
    enabled: boolean;
    scheduleType: string;
    schedule: unknown;
    payload?: { timezone?: unknown };
}

function scheduleString(job: NextRunJob): string {
    if (typeof job.schedule === 'string') return job.schedule;
    const s = job.schedule as Record<string, unknown> | null;
    const v = s?.[job.scheduleType] ?? s?.every ?? s?.cron ?? s?.at;
    return typeof v === 'string' ? v : '';
}

/**
 * When a job runs next, as an ISO time, or null when it won't (paused, a
 * one-shot already due, an interval whose live phase isn't known yet).
 * Read-only: a cron pattern is parsed paused, never armed.
 */
export function cronNextRunAt(
    job: NextRunJob,
    now = Date.now(),
    readPhase: (id: string) => LiveIntervalPhase | null = readLiveIntervalPhase
): string | null {
    if (!job.enabled) return null;
    const schedule = scheduleString(job);
    try {
        switch (job.scheduleType) {
            case 'at': {
                const t = Date.parse(schedule);
                return Number.isFinite(t) && t > now ? new Date(t).toISOString() : null;
            }
            case 'cron': {
                const tz = typeof job.payload?.timezone === 'string' ? job.payload.timezone : undefined;
                const cron = new Cron(schedule, { paused: true, ...(tz ? { timezone: tz } : {}) });
                try {
                    return cron.nextRun(new Date(now))?.toISOString() ?? null;
                } finally {
                    cron.stop();
                }
            }
            case 'every': {
                const phase = readPhase(job.id);
                if (!phase || phase.schedule !== schedule || !(phase.intervalMs > 0)) return null;
                let t = phase.nextTickAt;
                if (t < now) t += Math.ceil((now - t) / phase.intervalMs) * phase.intervalMs;
                return new Date(t).toISOString();
            }
        }
    } catch {
        /* a bad pattern has no next run */
    }
    return null;
}
