import { describe, expect, it } from 'vitest';
import { firstAvailableSidebarPinSlot, MAX_SIDEBAR_PINNED_THREADS, parseSidebarPinSlot } from './sidebarPins';

describe('sidebar pin slots', () => {
    it('accepts only the three stable slots or null for unpinning', () => {
        expect(MAX_SIDEBAR_PINNED_THREADS).toBe(3);
        expect(parseSidebarPinSlot(1)).toBe(1);
        expect(parseSidebarPinSlot(3)).toBe(3);
        expect(parseSidebarPinSlot(null)).toBeNull();
        expect(parseSidebarPinSlot(0)).toBeUndefined();
        expect(parseSidebarPinSlot(4)).toBeUndefined();
        expect(parseSidebarPinSlot('1')).toBeUndefined();
    });

    it('selects the first gap and reports a full area', () => {
        expect(firstAvailableSidebarPinSlot([1, 3])).toBe(2);
        expect(firstAvailableSidebarPinSlot([3, 2, 1])).toBeNull();
    });
});
