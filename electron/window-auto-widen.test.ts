import { describe, expect, it } from 'vitest';
import { planWidenBounds, sameRect } from './window-auto-widen';

const work = { x: 0, y: 25, width: 1512, height: 920 };

describe('planWidenBounds', () => {
    it('grows to the right, keeping the left edge, when there is room', () => {
        expect(planWidenBounds({ x: 100, y: 60, width: 900, height: 700 }, work, 1300)).toEqual({ x: 100, y: 60, width: 1300, height: 700 });
    });

    it('slides left only as far as the right screen edge requires', () => {
        expect(planWidenBounds({ x: 500, y: 60, width: 900, height: 700 }, work, 1300)).toEqual({ x: 212, y: 60, width: 1300, height: 700 });
    });

    it('never exceeds the work area', () => {
        expect(planWidenBounds({ x: 300, y: 60, width: 900, height: 700 }, work, 4000)).toEqual({ x: 0, y: 60, width: 1512, height: 700 });
    });

    it('respects a work area that does not start at 0 (secondary display)', () => {
        const right = { x: 1512, y: 0, width: 1920, height: 1080 };
        expect(planWidenBounds({ x: 3000, y: 40, width: 800, height: 700 }, right, 1200)).toEqual({ x: 2232, y: 40, width: 1200, height: 700 });
    });

    it('does nothing when the window is already wide enough', () => {
        expect(planWidenBounds({ x: 0, y: 60, width: 1400, height: 700 }, work, 1300)).toBeNull();
        expect(planWidenBounds({ x: 0, y: 60, width: 1512, height: 700 }, work, 4000)).toBeNull();
    });

    it('ignores nonsense input', () => {
        expect(planWidenBounds({ x: 0, y: 60, width: 900, height: 700 }, work, Number.NaN)).toBeNull();
    });
});

describe('sameRect', () => {
    it('tolerates the couple of pixels a window manager may round', () => {
        expect(sameRect({ x: 0, y: 0, width: 100, height: 100 }, { x: 1, y: 0, width: 101, height: 100 })).toBe(true);
        expect(sameRect({ x: 0, y: 0, width: 100, height: 100 }, { x: 0, y: 0, width: 140, height: 100 })).toBe(false);
    });
});
