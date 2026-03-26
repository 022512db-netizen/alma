import { useSyncExternalStore } from 'react';

// Global state for stream debug overlay visibility, persisted across component mounts.
let _debugEnabled = false;
const _listeners = new Set<() => void>();

export function setStreamDebugEnabled(v: boolean) {
    _debugEnabled = v;
    _listeners.forEach(fn => fn());
}

export function getStreamDebugEnabled(): boolean {
    return _debugEnabled;
}

function subscribe(listener: () => void) {
    _listeners.add(listener);
    return () => _listeners.delete(listener);
}

function getSnapshot() {
    return _debugEnabled;
}

/** Hook to read the current debug overlay state from anywhere */
export function useStreamDebugEnabled(): boolean {
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}
