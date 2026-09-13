/** One low-frequency clock per renderer, not a timer for every thread row. */
export function createMinuteClock({
    now = Date.now,
    isVisible = () => true,
    onVisibilityChange = () => () => {},
}: {
    now?: () => number;
    isVisible?: () => boolean;
    onVisibilityChange?: (listener: () => void) => () => void;
} = {}) {
    let snapshot = now();
    let timer: ReturnType<typeof setInterval> | undefined;
    let removeVisibilityListener: (() => void) | undefined;
    const listeners = new Set<() => void>();

    const update = () => {
        const next = now();
        if (next === snapshot) return;
        snapshot = next;
        for (const listener of Array.from(listeners)) listener();
    };
    const stopTimer = () => {
        if (timer !== undefined) clearInterval(timer);
        timer = undefined;
    };
    const refreshVisibility = () => {
        stopTimer();
        if (!listeners.size || !isVisible()) return;
        update();
        if (listeners.size && isVisible() && timer === undefined) timer = setInterval(update, 60000);
    };
    return {
        getSnapshot: () => snapshot,
        subscribe(listener: () => void) {
            // Separate registrations can safely share the same callback.
            const subscription = () => listener();
            listeners.add(subscription);
            if (listeners.size === 1) {
                removeVisibilityListener = onVisibilityChange(refreshVisibility);
                refreshVisibility();
            }
            return () => {
                listeners.delete(subscription);
                if (listeners.size) return;
                stopTimer();
                removeVisibilityListener?.();
                removeVisibilityListener = undefined;
            };
        },
    };
}
