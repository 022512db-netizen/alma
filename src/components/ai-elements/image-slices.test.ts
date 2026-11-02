import { describe, expect, it } from 'vitest';
import { planImageSlices } from './image-slices';

describe('planImageSlices', () => {
    it('fits an ordinary image in 1024×1024, as before', () => {
        expect(planImageSlices(4032, 3024)).toEqual([{ sx: 0, sy: 0, sw: 4032, sh: 3024, width: 1024, height: 768 }]);
        expect(planImageSlices(800, 600)).toEqual([{ sx: 0, sy: 0, sw: 800, sh: 600, width: 800, height: 600 }]);
    });

    it('cuts a long screenshot into readable, overlapping slices that cover it all', () => {
        const slices = planImageSlices(1170, 10000);
        expect(slices.length).toBeGreaterThan(1);
        for (const s of slices) {
            expect(s.width).toBe(1024);
            expect(s.height).toBe(1536);
            expect(s.sx).toBe(0);
            expect(s.sw).toBe(1170);
        }
        expect(slices[0].sy).toBe(0);
        expect(slices.at(-1)!.sy + slices.at(-1)!.sh).toBeCloseTo(10000);
        for (let i = 1; i < slices.length; i++) expect(slices[i].sy).toBeLessThan(slices[i - 1].sy + slices[i - 1].sh);
    });

    it('slices a wide panorama sideways', () => {
        const slices = planImageSlices(9000, 800);
        expect(slices.length).toBeGreaterThan(1);
        expect(slices.every(s => s.height === 800 && s.width === 1536 && s.sy === 0)).toBe(true);
        expect(slices.at(-1)!.sx + slices.at(-1)!.sw).toBeCloseTo(9000);
    });

    it('caps a very long image at 8 slices', () => {
        const slices = planImageSlices(1080, 60000);
        expect(slices.length).toBe(8);
        expect(slices.at(-1)!.sy + slices.at(-1)!.sh).toBeCloseTo(60000);
        expect(slices[0].width).toBeLessThan(1024);
    });

    it('keeps a moderately tall image whole', () => {
        expect(planImageSlices(1000, 1400)).toHaveLength(1);
        expect(planImageSlices(600, 1400)).toEqual([{ sx: 0, sy: 0, sw: 600, sh: 1400, width: 439, height: 1024 }]);
    });
});
