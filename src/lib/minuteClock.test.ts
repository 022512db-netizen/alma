import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createMinuteClock } from './minuteClock';

describe('shared visible minute clock', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date('2026-09-13T13:10:00Z'));
    });
    afterEach(() => vi.useRealTimers());

    it('uses one timer and visibility listener for many subscribers and cleans up the last', () => {
        const remove = vi.fn();
        const onVisibilityChange = vi.fn(() => remove);
        const clock = createMinuteClock({ onVisibilityChange });
        const first = vi.fn();
        const second = vi.fn();
        const unsubscribeFirst = clock.subscribe(first);
        const unsubscribeSecond = clock.subscribe(second);
        expect(vi.getTimerCount()).toBe(1);
        expect(onVisibilityChange).toHaveBeenCalledOnce();
        vi.advanceTimersByTime(60000);
        expect(first).toHaveBeenCalledOnce();
        expect(second).toHaveBeenCalledOnce();
        unsubscribeFirst();
        expect(vi.getTimerCount()).toBe(1);
        vi.advanceTimersByTime(60000);
        expect(first).toHaveBeenCalledOnce();
        expect(second).toHaveBeenCalledTimes(2);
        unsubscribeSecond();
        expect(vi.getTimerCount()).toBe(0);
        expect(remove).toHaveBeenCalledOnce();
    });

    it('does not notify or run timers when hidden and refreshes immediately on return', () => {
        let visible = true;
        let visibilityChanged = () => {};
        const clock = createMinuteClock({
            isVisible: () => visible,
            onVisibilityChange(listener) {
                visibilityChanged = listener;
                return () => {};
            },
        });
        const notified = vi.fn();
        const unsubscribe = clock.subscribe(notified);
        visible = false;
        visibilityChanged();
        vi.advanceTimersByTime(3600000);
        expect(vi.getTimerCount()).toBe(0);
        expect(notified).not.toHaveBeenCalled();
        visible = true;
        visibilityChanged();
        expect(clock.getSnapshot()).toBe(Date.now());
        expect(notified).toHaveBeenCalledOnce();
        expect(vi.getTimerCount()).toBe(1);
        unsubscribe();
    });

    it('starts no timer for an initially hidden window', () => {
        const clock = createMinuteClock({ isVisible: () => false });
        const unsubscribe = clock.subscribe(vi.fn());
        expect(vi.getTimerCount()).toBe(0);
        unsubscribe();
    });

    it('refreshes after unmounted time without requiring a message or API event', () => {
        const clock = createMinuteClock();
        const first = clock.subscribe(vi.fn());
        first();
        vi.advanceTimersByTime(2700000);
        const second = clock.subscribe(vi.fn());
        expect(clock.getSnapshot()).toBe(Date.now());
        second();
    });

    it('keeps getSnapshot stable between ticks and follows wall-clock changes', () => {
        const clock = createMinuteClock();
        const unsubscribe = clock.subscribe(vi.fn());
        const initial = clock.getSnapshot();
        vi.setSystemTime(new Date('2026-09-12T13:10:00Z'));
        expect(clock.getSnapshot()).toBe(initial);
        vi.advanceTimersByTime(60000);
        expect(clock.getSnapshot()).toBe(Date.now());
        unsubscribe();
    });

    it('unsubscribing one duplicate callback registration does not remove the other', () => {
        const clock = createMinuteClock();
        const listener = vi.fn();
        const first = clock.subscribe(listener);
        const second = clock.subscribe(listener);
        first();
        vi.advanceTimersByTime(60000);
        expect(listener).toHaveBeenCalledOnce();
        second();
        expect(vi.getTimerCount()).toBe(0);
    });

    it('does not restart a timer if the final listener unsubscribes during a visibility refresh', () => {
        let changed = () => {};
        const clock = createMinuteClock({
            onVisibilityChange(listener) {
                changed = listener;
                return () => {};
            },
        });
        const unsubscribe = clock.subscribe(() => unsubscribe());
        vi.setSystemTime(new Date('2026-09-13T14:10:00Z'));
        changed();
        expect(vi.getTimerCount()).toBe(0);
    });
});
