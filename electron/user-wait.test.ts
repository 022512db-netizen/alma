import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { afterActive, beginUserWait, userWaitState } from './user-wait';

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe('user waits', () => {
    it('counts overlapping waits once, by thread', () => {
        const end1 = beginUserWait('uw-a');
        vi.advanceTimersByTime(60_000);
        const end2 = beginUserWait('uw-a');
        vi.advanceTimersByTime(60_000);
        end1();
        end1();
        expect(userWaitState('uw-a')).toEqual({ waiting: true, total: 120_000 });
        vi.advanceTimersByTime(60_000);
        end2();
        vi.advanceTimersByTime(3_600_000);
        expect(userWaitState('uw-a')).toEqual({ waiting: false, total: 180_000 });
        expect(userWaitState('uw-b').waiting).toBe(false);
    });

    it('a clock stops while the thread waits on its user, then fires after the active time it owes', () => {
        const fn = vi.fn();
        const end = beginUserWait('uw-c');
        afterActive(300_000, () => userWaitState('uw-c'), fn);
        vi.advanceTimersByTime(8 * 3_600_000);
        expect(fn).not.toHaveBeenCalled();
        end();
        vi.advanceTimersByTime(299_000);
        expect(fn).not.toHaveBeenCalled();
        vi.advanceTimersByTime(31_000);
        expect(fn).toHaveBeenCalledOnce();
    });

    it('a wait in the middle pushes the clock back by its length', () => {
        const fn = vi.fn();
        afterActive(600_000, () => userWaitState('uw-d'), fn);
        vi.advanceTimersByTime(100_000);
        const end = beginUserWait('uw-d');
        vi.advanceTimersByTime(900_000);
        end();
        vi.advanceTimersByTime(499_000);
        expect(fn).not.toHaveBeenCalled();
        vi.advanceTimersByTime(2_000);
        expect(fn).toHaveBeenCalledOnce();
    });

    it('cancels, and is a plain timer without a state', () => {
        const fn = vi.fn();
        afterActive(1_000, undefined, fn);
        const stop = afterActive(1_000, () => userWaitState('uw-e'), fn);
        stop();
        vi.advanceTimersByTime(5_000);
        expect(fn).toHaveBeenCalledOnce();
    });
});
