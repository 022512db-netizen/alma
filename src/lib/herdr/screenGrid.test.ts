import { describe, expect, it } from 'vitest';
import { screenGrid } from './screenGrid';
import { rowPitch } from './rowPitch';

describe('screenGrid', () => {
    it('is the columns the width takes at the font size, and the rows the height takes', () => {
        // 13pt at 0.6 a point: 7.8px a cell; 780px is 100 cells. Rows at the 13pt pitch.
        const pitch = rowPitch(13, 2);
        expect(screenGrid(780, pitch * 30, 13, 0.6, 2, false)).toEqual({ cols: 100, rows: 30 });
        expect(screenGrid(779, pitch * 30 - 1, 13, 0.6, 2, false)).toEqual({ cols: 99, rows: 29 });
    });

    it('counts rows at the size fit mode draws them at', () => {
        // 100 columns fill 900px at 15pt, so rows are 15pt rows.
        const g = screenGrid(900, 600, 13, 0.6, 1, true)!;
        expect(g.cols).toBe(115);
        const size = 900 / (115 * 0.6);
        expect(g.rows).toBe(Math.floor(600 / rowPitch(size, 1) + 1e-3));
    });

    it('is nothing before the view is laid out, or with no room for a terminal', () => {
        expect(screenGrid(0, 500, 13, 0.6, 1, false)).toBeNull();
        expect(screenGrid(500, 0, 13, 0.6, 1, false)).toBeNull();
        expect(screenGrid(10, 500, 13, 0.6, 1, false)).toBeNull();
        expect(screenGrid(500, 10, 13, 0.6, 1, false)).toBeNull();
    });

    it('caps a side at 1000 cells', () => {
        expect(screenGrid(100000, 100000, 5, 0.6, 1, false)).toEqual({ cols: 1000, rows: 1000 });
    });
});
