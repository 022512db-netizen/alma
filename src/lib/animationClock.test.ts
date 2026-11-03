import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ANIMATION_CLOCK_FPS, ANIMATION_CLOCK_INACTIVE_FPS, nextTickDelay, subscribeAnimationClock } from './animationClock';

describe('animationClock', () => {
    let queued: Array<(ts: number) => void> = [];
    let frameRequests = 0;
    const runFrame = (ts: number) => {
        const callbacks = queued;
        queued = [];
        for (const cb of callbacks) cb(ts);
    };
    /** Drive a display at `hz` for `ms`: timers advance, then each vsync runs the queued frames. */
    const runDisplay = (hz: number, ms: number) => {
        const frameMs = 1000 / hz;
        for (let i = 1; i * frameMs <= ms; i += 1) {
            vi.advanceTimersByTime(frameMs);
            runFrame(i * frameMs);
        }
    };

    beforeEach(() => {
        queued = [];
        frameRequests = 0;
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
        vi.stubGlobal('requestAnimationFrame', (cb: (ts: number) => void) => {
            frameRequests += 1;
            queued.push(cb);
            return queued.length;
        });
        vi.stubGlobal('cancelAnimationFrame', () => {
            queued = [];
        });
    });

    afterEach(() => {
        vi.useRealTimers();
        vi.unstubAllGlobals();
    });

    it('ticks at most ANIMATION_CLOCK_FPS times a second on a 144 Hz display', () => {
        const a = vi.fn();
        const b = vi.fn();
        const offA = subscribeAnimationClock(a);
        const offB = subscribeAnimationClock(b);
        runDisplay(144, 1000);
        expect(a.mock.calls.length).toBeGreaterThan(15);
        expect(a.mock.calls.length).toBeLessThanOrEqual(ANIMATION_CLOCK_FPS + 1);
        // Every subscriber ticks on the same frames.
        expect(b.mock.calls).toEqual(a.mock.calls);
        offA();
        offB();
    });

    it('asks for one frame per tick, not one per vsync', () => {
        const off = subscribeAnimationClock(() => {});
        runDisplay(144, 1000);
        // The old skip-frames rAF loop requested a frame on every vsync (~144/s).
        expect(frameRequests).toBeLessThanOrEqual(ANIMATION_CLOCK_FPS + 2);
        off();
    });

    it('stops requesting frames once the last subscriber leaves', () => {
        const off = subscribeAnimationClock(() => {});
        expect(queued.length).toBe(1);
        runDisplay(60, 200);
        off();
        expect(queued.length).toBe(0);
        expect(vi.getTimerCount()).toBe(0);
        runDisplay(60, 500);
        expect(queued.length).toBe(0);
        // A second unsubscribe is a no-op.
        off();
    });

    it('waits longer between ticks while the window is in the background', () => {
        expect(nextTickDelay(true)).toBeLessThan(1000 / ANIMATION_CLOCK_FPS);
        expect(nextTickDelay(false)).toBeGreaterThan(1000 / (ANIMATION_CLOCK_INACTIVE_FPS + 1));
    });
});
