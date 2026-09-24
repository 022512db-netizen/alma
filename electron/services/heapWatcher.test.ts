import { describe, expect, it } from 'vitest';
import { isHeapSnapshotDiskBudgetAvailable, planHeapSnapshotPrune } from './heapWatcher';

describe('isHeapSnapshotDiskBudgetAvailable', () => {
    it('admits captures while existing snapshots remain below budget', () => {
        expect(isHeapSnapshotDiskBudgetAvailable([400, 500], 1_000, 50)).toBe(true);
    });

    it('refuses captures at or above budget', () => {
        expect(isHeapSnapshotDiskBudgetAvailable([400, 600], 1_000)).toBe(false);
        expect(isHeapSnapshotDiskBudgetAvailable([1_200], 1_000)).toBe(false);
        expect(isHeapSnapshotDiskBudgetAvailable([400], 1_000, 600)).toBe(false);
    });
});

describe('planHeapSnapshotPrune', () => {
    const file = (name: string, size: number, mtimeMs: number) => ({ name, size, mtimeMs });

    it('keeps everything that fits the budget', () => {
        expect(planHeapSnapshotPrune([file('a', 300, 1), file('b', 300, 2)], 1_000)).toEqual([]);
    });

    it('deletes the oldest files first until the rest fits', () => {
        const files = [file('old', 400, 1), file('mid', 400, 2), file('new', 400, 3)];
        expect(planHeapSnapshotPrune(files, 1_000)).toEqual(['old']);
    });

    it('makes room for the incoming capture', () => {
        const files = [file('old', 400, 1), file('new', 400, 2)];
        expect(planHeapSnapshotPrune(files, 1_000, 500)).toEqual(['old']);
        expect(planHeapSnapshotPrune(files, 1_000, 700)).toEqual(['new', 'old']);
    });

    it('clears a pile far over budget down to the newest files', () => {
        const files = Array.from({ length: 364 }, (_, i) => file(`s${i}`, 120, i));
        const removed = planHeapSnapshotPrune(files, 1_000);
        expect(removed).toHaveLength(364 - 8);
        expect(removed).not.toContain('s363');
        expect(removed).toContain('s0');
    });
});
