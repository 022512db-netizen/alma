import { describe, expect, it } from 'vitest';
import { forgetIntervalPhase, intervalPhaseReader, observeIntervalPhase, readLiveIntervalPhase, setIntervalPhaseSource } from './liveIntervalPhases';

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
    it("reads the Go scheduler's phases while it keeps them, and this process's when it cannot say", async () => {
        const owner = {};
        observeIntervalPhase(owner, 'phase-src', '5m', 300_000, 1000);
        try {
            setIntervalPhaseSource(async () => new Map([['phase-go', { schedule: '10m', intervalMs: 600_000, nextTickAt: 900_000 }]]));
            const read = await intervalPhaseReader(5000);
            expect(read('phase-go')).toEqual({ schedule: '10m', intervalMs: 600_000, nextTickAt: 900_000, observedAt: 5000 });
            expect(read('phase-src')).toBeNull();
            setIntervalPhaseSource(async () => null);
            expect((await intervalPhaseReader(5000))('phase-src')).toMatchObject({ nextTickAt: 301_000, observedAt: 5000 });
            setIntervalPhaseSource(() => Promise.reject(new Error('down')));
            expect((await intervalPhaseReader(5000))('phase-go')).toBeNull();
        } finally {
            setIntervalPhaseSource(null);
            forgetIntervalPhase(owner, 'phase-src');
        }
    });
});
