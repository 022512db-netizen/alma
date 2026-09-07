import { afterEach, describe, expect, it, vi } from 'vitest';
import { createLoadingWatchdog } from './loadingWatchdog';

describe('createLoadingWatchdog', () => {
    afterEach(() => vi.useRealTimers());

    it('ends a loading state that never receives a terminal event', async () => {
        vi.useFakeTimers();
        const onTimeout = vi.fn();
        const watchdog = createLoadingWatchdog(onTimeout, 30_000);

        watchdog.start();
        await vi.advanceTimersByTimeAsync(30_000);

        expect(onTimeout).toHaveBeenCalledOnce();
    });

    it('does not fire after a normal stop or failure clears it', async () => {
        vi.useFakeTimers();
        const onTimeout = vi.fn();
        const watchdog = createLoadingWatchdog(onTimeout, 30_000);

        watchdog.start();
        watchdog.clear();
        await vi.advanceTimersByTimeAsync(30_000);

        expect(onTimeout).not.toHaveBeenCalled();
    });

    it('resets the deadline when a newer navigation starts', async () => {
        vi.useFakeTimers();
        const onTimeout = vi.fn();
        const watchdog = createLoadingWatchdog(onTimeout, 30_000);

        watchdog.start();
        await vi.advanceTimersByTimeAsync(20_000);
        watchdog.start();
        await vi.advanceTimersByTimeAsync(20_000);
        expect(onTimeout).not.toHaveBeenCalled();
        await vi.advanceTimersByTimeAsync(10_000);

        expect(onTimeout).toHaveBeenCalledOnce();
    });
});
