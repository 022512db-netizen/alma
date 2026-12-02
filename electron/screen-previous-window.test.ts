import { describe, expect, it } from 'vitest';
import { previousWindow } from './screen-previous-window';

describe('previousWindow', () => {
    it('is the first window of another app than the front one', () => {
        const rows = [
            { id: 1, pid: 10, focused: true },
            { id: 2, pid: 10 },
            { id: 3, pid: 20 },
            { id: 4, pid: 30 },
        ];
        expect(previousWindow(rows)?.id).toBe(3);
    });

    it('takes the focused row as the front even when a panel sits above it', () => {
        const rows = [{ id: 5, pid: 40 }, { id: 1, pid: 10, focused: true }, { id: 3, pid: 20 }];
        expect(previousWindow(rows)?.id).toBe(5);
    });

    it('with no focused row, the top one is the front', () => {
        expect(previousWindow([{ id: 1, pid: 10 }, { id: 2, pid: 20 }])?.id).toBe(2);
    });

    it('is nothing with one app or none', () => {
        expect(previousWindow([{ id: 1, pid: 10, focused: true }, { id: 2, pid: 10 }])).toBeUndefined();
        expect(previousWindow([])).toBeUndefined();
    });
});
