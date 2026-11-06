import { describe, expect, it } from 'vitest';
import { LINE_HEIGHT, rowPitch } from './rowPitch';

describe('rowPitch', () => {
    const sizes = [5, 9.7, 11, 12, 13, 13.4, 14, 15, 17.3, 22];

    for (const dpr of [1, 1.25, 1.5, 1.75, 2]) {
        it(`puts every row edge on a device pixel at ${dpr}x`, () => {
            for (const size of sizes) {
                const pitch = rowPitch(size, dpr);
                // 200 rows down, still on a whole device pixel: no row edge is left on a fraction.
                for (const row of [1, 2, 3, 7, 24, 200]) {
                    const edge = row * pitch * dpr;
                    expect(Math.abs(edge - Math.round(edge))).toBeLessThan(1e-6);
                }
                // Within half a device pixel of the 1.25 line the view was laid out with.
                expect(Math.abs(pitch - size * LINE_HEIGHT)).toBeLessThanOrEqual(0.5 / dpr + 1e-9);
            }
        });
    }

    it('rounds the pitch the stripes came from to whole device pixels', () => {
        // 13px at 1.25x was 16.25 CSS px = 20.3125 device px a row; 14px, 17.5 CSS px.
        expect(rowPitch(13, 1.25)).toBe(16);
        expect(rowPitch(14, 1.25)).toBeCloseTo(22 / 1.25, 9);
        expect(rowPitch(14, 1.5)).toBeCloseTo(26 / 1.5, 9);
        expect(rowPitch(14, 1.75)).toBeCloseTo(31 / 1.75, 9);
    });

    it('never draws a row under one device pixel, and treats an unknown scale as 1x', () => {
        expect(rowPitch(0.1, 1.5)).toBeCloseTo(1 / 1.5, 9);
        expect(rowPitch(13, 0)).toBe(16);
        expect(rowPitch(13, Number.NaN)).toBe(16);
    });
});
