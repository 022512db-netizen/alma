import { describe, expect, it } from 'vitest';
import { isHeapSnapshotDiskBudgetAvailable } from './heapWatcher';

describe('isHeapSnapshotDiskBudgetAvailable', () => {
    it('admits captures while existing snapshots remain below budget', () => {
        expect(isHeapSnapshotDiskBudgetAvailable([400, 500], 1_000, 50)).toBe(true);
    });

    it('refuses captures at or above budget without deleting diagnostics', () => {
        expect(isHeapSnapshotDiskBudgetAvailable([400, 600], 1_000)).toBe(false);
        expect(isHeapSnapshotDiskBudgetAvailable([1_200], 1_000)).toBe(false);
        expect(isHeapSnapshotDiskBudgetAvailable([400], 1_000, 600)).toBe(false);
    });
});
