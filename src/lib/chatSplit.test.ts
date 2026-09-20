import { describe, expect, it } from 'vitest';
import { clampSplitRatio, splitAfterDrop, splitZoneAt } from './chatSplit';

describe('splitZoneAt', () => {
    it('reads the left and right bands as sides', () => {
        expect(splitZoneAt(10, 300, 1000, 800)).toBe('left');
        expect(splitZoneAt(990, 300, 1000, 800)).toBe('right');
    });

    it('reads the lower middle as bottom and the upper middle as nothing', () => {
        expect(splitZoneAt(500, 700, 1000, 800)).toBe('bottom');
        expect(splitZoneAt(500, 100, 1000, 800)).toBeNull();
    });

    it('lets the sides win in the lower corners', () => {
        expect(splitZoneAt(20, 780, 1000, 800)).toBe('left');
        expect(splitZoneAt(980, 780, 1000, 800)).toBe('right');
    });

    it('ignores degenerate or outside points', () => {
        expect(splitZoneAt(5, 5, 0, 0)).toBeNull();
        expect(splitZoneAt(-1, 5, 100, 100)).toBeNull();
    });
});

describe('splitAfterDrop', () => {
    it('opens the dropped thread on the requested side', () => {
        expect(splitAfterDrop(null, 'a', 'b', 'right')).toEqual({ threadId: 'b', side: 'right' });
    });

    it('is a no-op for the pane’s own thread', () => {
        const current = { threadId: 'c', side: 'left' as const };
        expect(splitAfterDrop(current, 'a', 'a', 'right')).toBe(current);
    });

    it('keeps the same object when nothing changes, moves the pane when the side changes', () => {
        const current = { threadId: 'b', side: 'right' as const };
        expect(splitAfterDrop(current, 'a', 'b', 'right')).toBe(current);
        expect(splitAfterDrop(current, 'a', 'b', 'bottom')).toEqual({ threadId: 'b', side: 'bottom' });
    });
});

describe('clampSplitRatio', () => {
    it('keeps both panes at least the minimum', () => {
        expect(clampSplitRatio(0.05, 1000, 280)).toBeCloseTo(0.28);
        expect(clampSplitRatio(0.95, 1000, 280)).toBeCloseTo(0.72);
        expect(clampSplitRatio(0.5, 1000, 280)).toBe(0.5);
    });

    it('falls back to half when the pane cannot fit two minimums', () => {
        expect(clampSplitRatio(0.1, 400, 280)).toBe(0.5);
        expect(clampSplitRatio(Number.NaN, 1000, 280)).toBe(0.5);
    });
});
