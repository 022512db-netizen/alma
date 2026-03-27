import { useSyncExternalStore } from 'react';

// Global state for scroll debug overlay visibility, persisted across component mounts.
let _debugEnabled = false;
const _listeners = new Set<() => void>();

export function setScrollDebugEnabled(v: boolean) {
    _debugEnabled = v;
    _listeners.forEach(fn => fn());
}

export function getScrollDebugEnabled(): boolean {
    return _debugEnabled;
}

function subscribe(listener: () => void) {
    _listeners.add(listener);
    return () => _listeners.delete(listener);
}

function getSnapshot() {
    return _debugEnabled;
}

/** Hook to read the current scroll debug overlay state from anywhere */
export function useScrollDebugEnabled(): boolean {
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}
