import { describe, expect, it } from 'vitest';
import { SCROLL_GRACE_MS, ScrollLedger } from './chrome-live-scroll';

describe('ScrollLedger', () => {
    it('takes the scrolls a frame has moved the page by', () => {
        const l = new ScrollLedger();
        expect(l.onFrame(0, 1, 0)).toBe(0);
        const a = l.add(1, 30);
        const b = l.add(2, 20);
        l.sent(a);
        // Sent but not painted yet.
        expect(l.onFrame(0, 1, 5)).toBe(0);
        l.done(a, 10);
        l.sent(b);
        expect(l.onFrame(30, 1, 12)).toBe(1);
        // b is on its way and the page moved by it.
        expect(l.onFrame(50, 1, 14)).toBe(2);
    });

    it('takes several scrolls one frame shows at once, never one not sent yet', () => {
        const l = new ScrollLedger();
        l.onFrame(100, 1, 0);
        for (const [id, dy] of [
            [1, 10],
            [2, 12],
            [3, 8],
        ]) {
            const e = l.add(id, dy);
            l.sent(e);
        }
        const waiting = l.add(4, 40);
        expect(l.onFrame(130, 1, 5)).toBe(3);
        l.sent(waiting);
        expect(l.onFrame(170, 1, 6)).toBe(4);
    });

    it('measures in DIP: a page shown at 0.4× moves 2.5 CSS px per wheel px', () => {
        const l = new ScrollLedger();
        l.onFrame(0, 0.4, 0);
        const e = l.add(1, 40);
        l.sent(e);
        expect(l.onFrame(100, 0.4, 1)).toBe(1);
        expect(l.y).toBeCloseTo(40);
    });

    it('takes a scroll that moved no document once Chrome has had it a moment', () => {
        const l = new ScrollLedger();
        l.onFrame(500, 1, 0);
        const e = l.add(1, 60);
        l.sent(e);
        l.done(e, 100);
        // An inner scroller painted; the document stayed.
        expect(l.onFrame(500, 1, 110)).toBe(0);
        expect(l.nextIdleAt()).toBe(100 + SCROLL_GRACE_MS);
        expect(l.idle(100 + SCROLL_GRACE_MS - 1)).toBe(false);
        expect(l.idle(100 + SCROLL_GRACE_MS)).toBe(true);
        expect(l.applied).toBe(1);
        expect(l.nextIdleAt()).toBeNull();
    });

    it('does not take a scroll for a move it does not explain', () => {
        const l = new ScrollLedger();
        l.onFrame(0, 1, 0);
        const e = l.add(1, 100);
        l.sent(e);
        // The page moved 10px on its own (an anchor, a script).
        expect(l.onFrame(10, 1, 1)).toBe(0);
        expect(l.onFrame(110, 1, 2)).toBe(1);
    });

    it('merges a scroll into the one still waiting', () => {
        const l = new ScrollLedger();
        l.onFrame(0, 1, 0);
        const e = l.add(1, 10);
        l.merge(e, 2, 15);
        l.sent(e);
        expect(l.onFrame(25, 1, 1)).toBe(2);
    });

    it('lets everything go on reset', () => {
        const l = new ScrollLedger();
        l.onFrame(0, 1, 0);
        l.add(1, 10);
        l.add(5, 10);
        l.reset();
        expect(l.applied).toBe(5);
        expect(l.y).toBeNull();
    });
});
