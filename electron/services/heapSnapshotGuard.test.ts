import { describe, expect, it } from 'vitest';
import { HeapSnapshotGuard } from './heapSnapshotGuard';

describe('HeapSnapshotGuard', () => {
    it('allows only one main or renderer snapshot at a time', () => {
        const guard = new HeapSnapshotGuard({ maxSnapshots: 3, cooldownMs: 0 });
        const main = guard.acquire('main');

        expect(main.acquired).toBe(true);
        expect(guard.acquire('renderer:42')).toEqual({ acquired: false, reason: 'busy' });

        if (main.acquired) main.release();
        expect(guard.acquire('renderer:42').acquired).toBe(true);
    });

    it('starts cooldown only after the active snapshot releases', () => {
        let now = 1_000;
        const guard = new HeapSnapshotGuard({ maxSnapshots: 3, cooldownMs: 5_000, now: () => now });
        const first = guard.acquire('main');
        expect(first.acquired).toBe(true);

        now = 20_000;
        if (first.acquired) first.release();
        now = 24_999;
        expect(guard.acquire('renderer:7')).toEqual({ acquired: false, reason: 'cooldown' });

        now = 25_000;
        expect(guard.acquire('renderer:7').acquired).toBe(true);
    });

    it('counts failed or released attempts toward the hard session cap', () => {
        const guard = new HeapSnapshotGuard({ maxSnapshots: 1, cooldownMs: 0 });
        const first = guard.acquire('main');
        expect(first.acquired).toBe(true);
        if (first.acquired) first.release();

        expect(guard.acquire('main')).toEqual({ acquired: false, reason: 'limit' });
        expect(guard.acquire('renderer:9')).toEqual({ acquired: false, reason: 'limit' });
    });

    it('makes release idempotent', () => {
        let now = 0;
        const guard = new HeapSnapshotGuard({ maxSnapshots: 2, cooldownMs: 100, now: () => now });
        const first = guard.acquire('main');
        if (!first.acquired) throw new Error('expected first snapshot admission');

        first.release();
        now = 1_000;
        first.release();

        expect(guard.acquire('renderer:1').acquired).toBe(true);
    });
});
