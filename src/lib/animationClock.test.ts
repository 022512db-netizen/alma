import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ANIMATION_CLOCK_FPS, isTickDue, shimmerPosition, subscribeAnimationClock } from './animationClock';

describe('animationClock', () => {
    let queued: Array<(ts: number) => void> = [];
    const runFrame = (ts: number) => {
        const callbacks = queued;
        queued = [];
        for (const cb of callbacks) cb(ts);
    };

    beforeEach(() => {
        queued = [];
        vi.stubGlobal('requestAnimationFrame', (cb: (ts: number) => void) => {
            queued.push(cb);
            return queued.length;
        });
        vi.stubGlobal('cancelAnimationFrame', () => {
            queued = [];
        });
    });

    afterEach(() => {
        vi.unstubAllGlobals();
    });

    it('ticks at most ANIMATION_CLOCK_FPS times a second on a 120 Hz display', () => {
        const a = vi.fn();
        const b = vi.fn();
        const offA = subscribeAnimationClock(a);
        const offB = subscribeAnimationClock(b);
        for (let i = 0; i <= 120; i += 1) runFrame(i * (1000 / 120));
        expect(a.mock.calls.length).toBeGreaterThan(15);
        expect(a.mock.calls.length).toBeLessThanOrEqual(ANIMATION_CLOCK_FPS + 1);
        // Every subscriber ticks on the same frames.
        expect(b.mock.calls).toEqual(a.mock.calls);
        offA();
        offB();
    });

    it('stops requesting frames once the last subscriber leaves', () => {
        const off = subscribeAnimationClock(() => {});
        expect(queued.length).toBe(1);
        off();
        expect(queued.length).toBe(0);
        // A second unsubscribe is a no-op.
        off();
    });

    it('lets a 60 Hz display tick on every third frame, not drift by a frame', () => {
        expect(isTickDue(50, 0)).toBe(true);
        expect(isTickDue(16.7 * 2, 0)).toBe(false);
        expect(isTickDue(39.5, 0)).toBe(true);
    });

    it('sweeps the shimmer across the same range as the CSS keyframes', () => {
        expect(shimmerPosition(0)).toBe('-100.0%');
        expect(shimmerPosition(1000)).toBe('75.0%');
        expect(shimmerPosition(2000)).toBe('-100.0%');
        expect(shimmerPosition(1999)).toBe('249.8%');
    });
});
