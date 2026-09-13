import { describe, expect, it } from 'vitest';
import { Virtualizer } from '@tanstack/react-virtual';

describe('sidebar uses real row starts, not clamped scroll alignment', () => {
    const create = () =>
        new Virtualizer<Element, Element>({
            count: 4,
            getScrollElement: () => null,
            estimateSize: () => 60,
            observeElementRect: () => {},
            observeElementOffset: () => {},
            scrollToFn: () => {},
            initialRect: { width: 250, height: 160 },
            scrollPaddingStart: 15,
        });
    it('refreshes the public cache through getVirtualItems', () => {
        const rows = create();
        rows.getVirtualItems();
        expect(rows.measurementsCache.map(item => item.start)).toEqual([0, 60, 120, 180]);
    });
    it('preserves variable heights after measurement changes', () => {
        const rows = create();
        rows.getVirtualItems();
        rows.resizeItem(1, 130);
        rows.getVirtualItems();
        expect(rows.measurementsCache.map(item => item.start)).toEqual([0, 60, 190, 250]);
    });
    it('does not substitute the end-clamped alignment offset for the final header start', () => {
        const rows = create();
        rows.getVirtualItems();
        expect(rows.measurementsCache[3].start).toBe(180);
        expect(rows.getOffsetForIndex(3, 'start')?.[0]).not.toBe(180);
    });
});
