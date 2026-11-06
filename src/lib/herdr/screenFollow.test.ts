import { describe, expect, it } from 'vitest';
import { changedRows, scrollToShow } from './screenFollow';

describe('changedRows', () => {
    it('finds the rows a redraw changed', () => {
        expect(changedRows(['a', 'b', 'c'], ['a', 'b', 'c'])).toBeNull();
        expect(changedRows(['a', '› b', 'c', '1 / 7'], ['a', 'b', '› c', '2 / 7'])).toEqual([1, 3]);
        expect(changedRows(['$ '], ['$ ', 'out', '$ '])).toEqual([1, 2]);
        expect(changedRows(['x', 'y', 'z'], ['x'])).toEqual([1, 2]);
    });
});

describe('scrollToShow', () => {
    const row = 20;
    const view = 200; // ten rows

    it('leaves rows already in view alone', () => {
        expect(scrollToShow(400, 420, 300, view)).toBeNull();
    });

    it('shows a picker that opened on a pane taller than the view from its top, not its key hints', () => {
        // A 40-row Codex /resume picker: header at row 0, key hints at row 39; the view was pinned to the bottom.
        const pinnedBottom = 40 * row - view;
        expect(scrollToShow(0, 40 * row, pinnedBottom, view, row)).toBe(0);
    });

    it('follows a selection moving above the view', () => {
        expect(scrollToShow(5 * row, 6 * row, 30 * row, view, row)).toBe(4 * row);
    });

    it('follows a selection moving below the view with as little scroll as it can', () => {
        expect(scrollToShow(20 * row, 21 * row, 0, view, row)).toBe(21 * row - view + row);
    });
});
