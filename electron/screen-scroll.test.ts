import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { foldScroll, parseScrollInfo, sameScrollInfo, scrollInfoMessage, ScrollInfoWatch, type ScrollInfo } from './screen-scroll';

describe('foldScroll', () => {
    it('adds the deltas and keeps the latest position', () => {
        const a = { x: 0.1, y: 0.2, dx: 3, dy: -10 };
        const b = { x: 0.15, y: 0.25, dx: -1, dy: -7.5 };
        expect(foldScroll(a, b)).toEqual({ x: 0.15, y: 0.25, dx: 2, dy: -17.5 });
    });
});

describe('parseScrollInfo', () => {
    it('takes a value and the visible share', () => {
        expect(parseScrollInfo({ value: 0.25, visible: 0.4 })).toEqual({ value: 0.25, visible: 0.4 });
    });
    it('clamps the value', () => {
        expect(parseScrollInfo({ value: 1.2 })).toEqual({ value: 1 });
        expect(parseScrollInfo({ value: -0.1 })).toEqual({ value: 0 });
    });
    it('is none for content that fits, or anything malformed', () => {
        expect(parseScrollInfo({ value: 0, visible: 1 })).toBeNull();
        expect(parseScrollInfo(null)).toBeNull();
        expect(parseScrollInfo({ value: 'x' })).toBeNull();
        expect(parseScrollInfo({ value: Number.NaN })).toBeNull();
    });
    it('leaves out a visible share that makes no sense', () => {
        expect(parseScrollInfo({ value: 0.5, visible: 0 })).toEqual({ value: 0.5 });
    });
});

describe('sameScrollInfo', () => {
    it('ignores jitter below what a phone bar can show', () => {
        expect(sameScrollInfo({ value: 0.5, visible: 0.3 }, { value: 0.5002, visible: 0.301 })).toBe(true);
        expect(sameScrollInfo({ value: 0.5, visible: 0.3 }, { value: 0.51, visible: 0.3 })).toBe(false);
        expect(sameScrollInfo({ value: 0.5 }, { value: 0.5, visible: 0.3 })).toBe(false);
        expect(sameScrollInfo(null, null)).toBe(true);
        expect(sameScrollInfo(null, { value: 0 })).toBe(false);
    });
});

describe('scrollInfoMessage', () => {
    it('says none with no value', () => {
        expect(scrollInfoMessage(null)).toEqual({ type: 'scroll_info' });
        expect(scrollInfoMessage({ value: 0.3 })).toEqual({ type: 'scroll_info', value: 0.3 });
        expect(scrollInfoMessage({ value: 0.3, visible: 0.2 })).toEqual({ type: 'scroll_info', value: 0.3, visible: 0.2 });
    });
});

describe('ScrollInfoWatch', () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    const flush = async () => {
        for (let i = 0; i < 5; i++) await Promise.resolve();
    };

    it('reads at start, sends only changes, and says none when stopped', async () => {
        let info: ScrollInfo | null = { value: 0.1, visible: 0.5 };
        const read = vi.fn(async () => info);
        const sent: Record<string, unknown>[] = [];
        const w = new ScrollInfoWatch(read, m => sent.push(m), { settleMs: 100, busyMs: 50, idleMs: 1000 }, () => Date.now());
        w.start();
        await vi.advanceTimersByTimeAsync(0);
        await flush();
        expect(sent).toEqual([{ type: 'scroll_info', value: 0.1, visible: 0.5 }]);
        // The idle look finds nothing new: nothing sent.
        await vi.advanceTimersByTimeAsync(1000);
        await flush();
        expect(sent).toHaveLength(1);
        info = { value: 0.4, visible: 0.5 };
        await vi.advanceTimersByTimeAsync(1000);
        await flush();
        expect(sent[1]).toEqual({ type: 'scroll_info', value: 0.4, visible: 0.5 });
        w.stop();
        expect(sent[2]).toEqual({ type: 'scroll_info' });
    });

    it('waits for the pointer to rest before reading', async () => {
        const read = vi.fn(async () => null);
        const w = new ScrollInfoWatch(read, () => {}, { settleMs: 100, busyMs: 50, idleMs: 60_000 }, () => Date.now());
        w.start();
        await vi.advanceTimersByTimeAsync(0);
        expect(read).toHaveBeenCalledTimes(1);
        for (let i = 0; i < 5; i++) {
            w.moved();
            await vi.advanceTimersByTimeAsync(30);
        }
        expect(read).toHaveBeenCalledTimes(1);
        await vi.advanceTimersByTimeAsync(100);
        expect(read).toHaveBeenCalledTimes(2);
        w.stop();
    });

    it('reads at most every busyMs while scrolling, and once after', async () => {
        const read = vi.fn(async () => null);
        const w = new ScrollInfoWatch(read, () => {}, { settleMs: 100, busyMs: 50, idleMs: 60_000 }, () => Date.now());
        w.start();
        await vi.advanceTimersByTimeAsync(0);
        read.mockClear();
        for (let i = 0; i < 20; i++) {
            w.scrolled();
            await vi.advanceTimersByTimeAsync(10);
        }
        await vi.advanceTimersByTimeAsync(100);
        // 200 ms of steps every 10 ms: about one read per 50 ms, not twenty.
        expect(read.mock.calls.length).toBeGreaterThanOrEqual(3);
        expect(read.mock.calls.length).toBeLessThanOrEqual(6);
        w.stop();
    });

    it('never has two reads out at once', async () => {
        let release: (() => void) | null = null;
        let out = 0;
        let most = 0;
        const read = vi.fn(
            () =>
                new Promise<ScrollInfo | null>(resolve => {
                    out += 1;
                    most = Math.max(most, out);
                    release = () => {
                        out -= 1;
                        resolve(null);
                    };
                })
        );
        const w = new ScrollInfoWatch(read, () => {}, { settleMs: 0, busyMs: 0, idleMs: 60_000 }, () => Date.now());
        w.start();
        await vi.advanceTimersByTimeAsync(0);
        w.scrolled();
        await vi.advanceTimersByTimeAsync(0);
        w.scrolled();
        await vi.advanceTimersByTimeAsync(0);
        expect(read).toHaveBeenCalledTimes(1);
        (release as unknown as () => void)();
        await flush();
        // The reasons that came meanwhile make one more read, after.
        expect(read).toHaveBeenCalledTimes(2);
        expect(most).toBe(1);
        w.stop();
    });

    it('shows what a scroll_to left, at once', async () => {
        const sent: Record<string, unknown>[] = [];
        const w = new ScrollInfoWatch(async () => ({ value: 0.9, visible: 0.2 }), m => sent.push(m), { idleMs: 60_000 }, () => Date.now());
        w.start();
        w.note({ value: 0.6, visible: 0.2 });
        expect(sent).toEqual([{ type: 'scroll_info', value: 0.6, visible: 0.2 }]);
        w.stop();
    });

    it('stops for good on a helper that does not know the request', async () => {
        const read = vi.fn(async (): Promise<ScrollInfo | null> => {
            throw new Error('unknown cmd: remote_scroll_info');
        });
        const w = new ScrollInfoWatch(read, () => {}, { idleMs: 100 }, () => Date.now());
        w.start();
        await vi.advanceTimersByTimeAsync(0);
        await flush();
        await vi.advanceTimersByTimeAsync(1000);
        w.start();
        await vi.advanceTimersByTimeAsync(1000);
        expect(read).toHaveBeenCalledTimes(1);
    });

    it('keeps going after any other error', async () => {
        let n = 0;
        const read = vi.fn(async (): Promise<ScrollInfo | null> => {
            n += 1;
            if (n === 1) throw new Error('connection_reset');
            return null;
        });
        const w = new ScrollInfoWatch(read, () => {}, { idleMs: 100 }, () => Date.now());
        w.start();
        await vi.advanceTimersByTimeAsync(250);
        expect(read.mock.calls.length).toBeGreaterThanOrEqual(2);
        w.stop();
    });
});
