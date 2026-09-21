import { describe, expect, it } from 'vitest';
import { maxPanesFor, normalizeRatios, resizeSplitRatios, splitZoneAt, visiblePaneRange } from './chatSplit';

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

    it('offers only the ends along an existing group’s axis', () => {
        expect(splitZoneAt(500, 700, 1000, 800, 'row')).toBeNull();
        expect(splitZoneAt(10, 700, 1000, 800, 'row')).toBe('left');
        expect(splitZoneAt(500, 100, 1000, 800, 'column')).toBe('top');
        expect(splitZoneAt(500, 700, 1000, 800, 'column')).toBe('bottom');
        expect(splitZoneAt(10, 400, 1000, 800, 'column')).toBeNull();
    });

    it('ignores degenerate or outside points', () => {
        expect(splitZoneAt(5, 5, 0, 0)).toBeNull();
        expect(splitZoneAt(-1, 5, 100, 100)).toBeNull();
    });
});

describe('maxPanesFor', () => {
    it('counts whole minimum-width panes, never fewer than two', () => {
        expect(maxPanesFor(1180, 280)).toBe(4);
        expect(maxPanesFor(900, 280)).toBe(3);
        expect(maxPanesFor(400, 280)).toBe(2);
        expect(maxPanesFor(0, 280)).toBe(2);
    });
});

describe('normalizeRatios', () => {
    it('falls back to equal shares for a missing or malformed list', () => {
        expect(normalizeRatios(undefined, 3)).toEqual([1 / 3, 1 / 3, 1 / 3]);
        expect(normalizeRatios([0.5, 0.5], 3)).toEqual([1 / 3, 1 / 3, 1 / 3]);
        expect(normalizeRatios([0.5, Number.NaN], 2)).toEqual([0.5, 0.5]);
    });

    it('rescales a list that does not sum to one', () => {
        expect(normalizeRatios([1, 3], 2)).toEqual([0.25, 0.75]);
    });
});

describe('resizeSplitRatios', () => {
    it('moves only the two panes around the divider and keeps both at the minimum', () => {
        expect(resizeSplitRatios([0.5, 0.5], 0, 0.1, 1000, 280)).toEqual([0.6, 0.4]);
        expect(resizeSplitRatios([0.5, 0.5], 0, 0.4, 1000, 280)).toEqual([0.72, 0.28]);
        const three = resizeSplitRatios([1 / 3, 1 / 3, 1 / 3], 1, -0.5, 1200, 280);
        expect(three[0]).toBeCloseTo(1 / 3);
        expect(three[1]).toBeCloseTo(280 / 1200);
        expect(three[2]).toBeCloseTo(2 / 3 - 280 / 1200);
    });

    it('leaves the shares alone when the pair cannot fit two minimums, or the index is off', () => {
        expect(resizeSplitRatios([0.5, 0.5], 0, 0.1, 400, 280)).toEqual([0.5, 0.5]);
        expect(resizeSplitRatios([0.5, 0.5], 1, 0.1, 1000, 280)).toEqual([0.5, 0.5]);
    });
});

describe('visiblePaneRange', () => {
    it('shows every pane when they fit', () => {
        expect(visiblePaneRange(3, 1, 3)).toEqual([0, 3]);
        expect(visiblePaneRange(2, 0, 5)).toEqual([0, 2]);
    });

    it('keeps the first panes while the routed one is among them', () => {
        expect(visiblePaneRange(4, 0, 2)).toEqual([0, 2]);
        expect(visiblePaneRange(4, 1, 2)).toEqual([0, 2]);
    });

    it('slides the window so the routed pane stays in view', () => {
        expect(visiblePaneRange(4, 2, 2)).toEqual([1, 3]);
        expect(visiblePaneRange(4, 3, 2)).toEqual([2, 4]);
        expect(visiblePaneRange(4, 3, 3)).toEqual([1, 4]);
    });

    it('tolerates a routed index outside the group', () => {
        expect(visiblePaneRange(4, -1, 2)).toEqual([0, 2]);
        expect(visiblePaneRange(4, 9, 2)).toEqual([2, 4]);
    });
});
