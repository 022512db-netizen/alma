import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { WindowFits, type WindowFitOps } from './screen-window-fit';
import type { WindowFrame } from './tools/computerUseManager';

const at = (x: number, y: number, width: number, height: number): WindowFrame => ({ x, y, width, height });

function fakeMac() {
    const frames = new Map<number, WindowFrame>([[7, at(100, 100, 1200, 800)]]);
    const calls: string[] = [];
    const ops: WindowFitOps = {
        fit: async (id, w, h) => {
            calls.push(`fit ${id} ${w}x${h}`);
            const before = frames.get(id);
            if (!before) throw new Error('window_closed');
            const frame = at(before.x, before.y, w, h);
            frames.set(id, frame);
            return { before, frame };
        },
        place: async (id, frame, expect) => {
            calls.push(`place ${id}`);
            const now = frames.get(id);
            if (!now || (expect && JSON.stringify(now) !== JSON.stringify(expect))) return { placed: false };
            frames.set(id, frame);
            return { placed: true };
        },
    };
    return { frames, calls, ops };
}

describe('WindowFits', () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it('puts the window back a moment after its phone lets it go', async () => {
        const mac = fakeMac();
        const fits = new WindowFits(mac.ops, 4000, () => {});
        expect(await fits.fit('a', 7, 402, 760)).toEqual(at(100, 100, 402, 760));
        fits.release('a');
        await vi.advanceTimersByTimeAsync(3999);
        expect(mac.frames.get(7)).toEqual(at(100, 100, 402, 760));
        await vi.advanceTimersByTimeAsync(1);
        expect(mac.frames.get(7)).toEqual(at(100, 100, 1200, 800));
    });

    it('a reconnect takes the window again before it goes back, and keeps its first frame', async () => {
        const mac = fakeMac();
        const fits = new WindowFits(mac.ops, 4000, () => {});
        await fits.fit('a', 7, 402, 760);
        fits.release('a');
        await vi.advanceTimersByTimeAsync(1000);
        await fits.fit('b', 7, 760, 402); // the phone turned on its side meanwhile
        await vi.advanceTimersByTimeAsync(10_000);
        expect(mac.calls).toEqual(['fit 7 402x760', 'fit 7 760x402']);
        fits.release('b');
        await vi.advanceTimersByTimeAsync(4000);
        expect(mac.frames.get(7)).toEqual(at(100, 100, 1200, 800));
    });

    it('leaves a window someone moved at the computer where they put it', async () => {
        const mac = fakeMac();
        const fits = new WindowFits(mac.ops, 4000, () => {});
        await fits.fit('a', 7, 402, 760);
        mac.frames.set(7, at(300, 50, 500, 700));
        fits.release('a');
        await vi.advanceTimersByTimeAsync(4000);
        expect(mac.frames.get(7)).toEqual(at(300, 50, 500, 700));
    });

    it('answers undefined when the Mac could not fit it, and holds nothing', async () => {
        const mac = fakeMac();
        const fits = new WindowFits(mac.ops, 4000, () => {});
        expect(await fits.fit('a', 9, 402, 760)).toBeUndefined();
        expect(fits.holds('a', 9)).toBe(false);
    });

    it('lets go of one window only when named', async () => {
        const mac = fakeMac();
        mac.frames.set(8, at(0, 0, 900, 600));
        const fits = new WindowFits(mac.ops, 4000, () => {});
        await fits.fit('a', 7, 402, 760);
        await fits.fit('a', 8, 402, 760);
        fits.release('a', 8);
        await vi.advanceTimersByTimeAsync(4000);
        expect(mac.frames.get(8)).toEqual(at(0, 0, 900, 600));
        expect(mac.frames.get(7)).toEqual(at(100, 100, 402, 760));
        expect(fits.holds('a', 7)).toBe(true);
    });
});
