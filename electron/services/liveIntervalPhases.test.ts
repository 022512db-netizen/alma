import { describe, expect, it } from 'vitest';
import { forgetIntervalPhase, observeIntervalPhase, readLiveIntervalPhase } from './liveIntervalPhases';

describe('live interval scheduler phase', () => {
    it('records actual callbacks, does not pretend overdue callbacks executed, and isolates owners', () => {
        const first = {};
        const second = {};
        observeIntervalPhase(first, 'phase-test', '5m', 300_000, 1000);
        expect(readLiveIntervalPhase('phase-test', 302_000)).toMatchObject({ nextTickAt: 301_000, observedAt: 302_000 });
        observeIntervalPhase(second, 'phase-test', '5m', 300_000, 302_000);
        forgetIntervalPhase(first, 'phase-test');
        expect(readLiveIntervalPhase('phase-test', 302_100)?.nextTickAt).toBe(602_000);
        forgetIntervalPhase(second, 'phase-test');
        expect(readLiveIntervalPhase('phase-test')).toBeNull();
    });
    it('rejects zero, overflow and fractional intervals instead of a native one-millisecond loop', () => {
        for (const duration of [0, -1, 0.5, Infinity, 2_147_483_648]) {
            expect(() => observeIntervalPhase({}, 'invalid', 'invalid', duration)).toThrow();
        }
        expect(readLiveIntervalPhase('invalid')).toBeNull();
    });
});
