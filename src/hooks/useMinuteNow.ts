import { useSyncExternalStore } from 'react';
import { createMinuteClock } from '@/lib/minuteClock';

const clock = createMinuteClock({
    isVisible: () => typeof document === 'undefined' || document.visibilityState !== 'hidden',
    onVisibilityChange(listener) {
        if (typeof document === 'undefined') return () => {};
        document.addEventListener('visibilitychange', listener);
        return () => document.removeEventListener('visibilitychange', listener);
    },
});

/** Updates displayed relative ages without API reads or background model calls. */
export function useMinuteNow() {
    useSyncExternalStore(clock.subscribe, clock.getSnapshot, clock.getSnapshot);
    // Other renders (e.g. a newly sent message) must use their current time,
    // not the previous minute tick, which can predate that new message.
    return Date.now();
}
