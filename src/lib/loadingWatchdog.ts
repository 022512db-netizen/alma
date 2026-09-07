export interface LoadingWatchdog {
    start: () => void;
    clear: () => void;
}

/** A resettable one-shot watchdog for UI loading indicators. */
export function createLoadingWatchdog(onTimeout: () => void, timeoutMs: number): LoadingWatchdog {
    let timer: ReturnType<typeof setTimeout> | null = null;

    const clear = () => {
        if (timer) clearTimeout(timer);
        timer = null;
    };

    return {
        start: () => {
            clear();
            timer = setTimeout(() => {
                timer = null;
                onTimeout();
            }, timeoutMs);
        },
        clear,
    };
}
