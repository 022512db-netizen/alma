import { describe, expect, it } from 'vitest';
import { parseThreadWindow, THREAD_WINDOW_MAX, windowActivePath } from './threadWindow';

const path = Array.from({ length: 10_000 }, (_, i) => `m${i}`);

describe('windowActivePath', () => {
    it('gives the last N for a tail', () => {
        const w = windowActivePath(path, { tail: 200 })!;
        expect(w.ids).toHaveLength(200);
        expect(w.ids[0]).toBe('m9800');
        expect(w.ids.at(-1)).toBe('m9999');
        expect(w.offset).toBe(9800);
        expect(w.total).toBe(10_000);
    });

    it('gives the whole path when the tail is longer than it', () => {
        const w = windowActivePath(['a', 'b'], { tail: 200 })!;
        expect(w).toEqual({ ids: ['a', 'b'], offset: 0, total: 2 });
    });

    it('pages back from an anchor without including it', () => {
        const w = windowActivePath(path, { before: 'm9800', limit: 200 })!;
        expect(w.ids[0]).toBe('m9600');
        expect(w.ids.at(-1)).toBe('m9799');
        expect(w.offset).toBe(9600);
    });

    it('stops at the start of the conversation', () => {
        const w = windowActivePath(path, { before: 'm50', limit: 200 })!;
        expect(w.ids).toHaveLength(50);
        expect(w.offset).toBe(0);
    });

    it('returns null for an anchor no longer on the path', () => {
        expect(windowActivePath(path, { before: 'gone', limit: 200 })).toBeNull();
    });

    it('pages through the whole path with nothing missed or repeated', () => {
        let w = windowActivePath(path, { tail: 333 })!;
        const seen = [...w.ids];
        while (w.offset > 0) {
            w = windowActivePath(path, { before: w.ids[0], limit: 333 })!;
            seen.unshift(...w.ids);
        }
        expect(seen).toEqual(path);
    });
});

describe('parseThreadWindow', () => {
    it('is undefined without tail or before, so old clients get every message', () => {
        expect(parseThreadWindow({})).toBeUndefined();
        expect(parseThreadWindow({ tail: '0' })).toBeUndefined();
        expect(parseThreadWindow({ tail: 'x' })).toBeUndefined();
    });

    it('reads a tail and clamps it', () => {
        expect(parseThreadWindow({ tail: '150' })).toEqual({ tail: 150 });
        expect(parseThreadWindow({ tail: '999999' })).toEqual({ tail: THREAD_WINDOW_MAX });
    });

    it('reads before with a default limit', () => {
        expect(parseThreadWindow({ before: 'm1' })).toEqual({ before: 'm1', limit: 200 });
        expect(parseThreadWindow({ before: 'm1', limit: '50' })).toEqual({ before: 'm1', limit: 50 });
    });
});
