import { describe, expect, it } from 'vitest';
import { cronNextRunAt } from './cronNextRun';

const now = Date.parse('2026-11-15T10:00:00Z');
const noPhase = () => null;

describe('cronNextRunAt', () => {
    it('is null while paused', () => {
        expect(cronNextRunAt({ id: 'a', enabled: false, scheduleType: 'cron', schedule: '0 9 * * *' }, now, noPhase)).toBeNull();
    });
    it('is a one-shot time only while it is ahead', () => {
        const job = { id: 'a', enabled: true, scheduleType: 'at', schedule: '2026-11-15T12:00:00Z' };
        expect(cronNextRunAt(job, now, noPhase)).toBe('2026-11-15T12:00:00.000Z');
        expect(cronNextRunAt({ ...job, schedule: '2026-11-15T09:00:00Z' }, now, noPhase)).toBeNull();
    });
    it('reads a cron pattern in its time zone', () => {
        const job = { id: 'a', enabled: true, scheduleType: 'cron', schedule: '0 9 * * *', payload: { timezone: 'UTC' } };
        expect(cronNextRunAt(job, now, noPhase)).toBe('2026-11-16T09:00:00.000Z');
        expect(cronNextRunAt({ ...job, schedule: { cron: '30 10 * * *' } }, now, noPhase)).toBe('2026-11-15T10:30:00.000Z');
    });
    it('takes an interval from its live phase, never from creation time', () => {
        const job = { id: 'a', enabled: true, scheduleType: 'every', schedule: '30m' };
        expect(cronNextRunAt(job, now, noPhase)).toBeNull();
        const phase = { schedule: '30m', intervalMs: 1_800_000, nextTickAt: now + 600_000, observedAt: now };
        expect(cronNextRunAt(job, now, () => phase)).toBe('2026-11-15T10:10:00.000Z');
        expect(cronNextRunAt(job, now, () => ({ ...phase, nextTickAt: now - 60_000 }))).toBe('2026-11-15T10:29:00.000Z');
        expect(cronNextRunAt(job, now, () => ({ ...phase, schedule: '1h' }))).toBeNull();
    });
    it('is null for a pattern that does not parse', () => {
        expect(cronNextRunAt({ id: 'a', enabled: true, scheduleType: 'cron', schedule: 'nope' }, now, noPhase)).toBeNull();
    });
});
