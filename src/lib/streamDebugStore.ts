import { useSyncExternalStore } from 'react';
import type { StreamDebugInfo } from '@/hooks/useSmoothStreamContent';

const defaultDebug: StreamDebugInfo = {
    targetText: '',
    displayedText: '',
    displayedPoint: 0,
    totalChars: 0,
    bufferChars: 0,
    currentCps: 0,
    arrivalCps: 0,
    streaming: false,
    phase: 'idle',
    renderStalls: 0,
    apiStalls: 0,
    cpsHistory: [],
    tpsHistory: [],
    bufferHistory: [],
};

let _state: StreamDebugInfo = defaultDebug;
const _listeners = new Set<() => void>();

/** Called by Response to publish stream debug info */
export function updateStreamDebug(info: StreamDebugInfo) {
    _state = info;
    _listeners.forEach(fn => fn());
}

export function getStreamDebug(): StreamDebugInfo {
    return _state;
}

function subscribe(listener: () => void) {
    _listeners.add(listener);
    return () => _listeners.delete(listener);
}

function getSnapshot() {
    return _state;
}

/** Hook to read stream debug info from anywhere */
export function useStreamDebugInfo(): StreamDebugInfo {
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

/**
 * Selector hook that returns ONLY the stream phase.
 *
 * `updateStreamDebug` fires on every smooth-stream RAF tick, and each call
 * replaces `_state` with a fresh object. Any component reading the whole object
 * via `useStreamDebugInfo` therefore re-renders every frame during generation.
 * VirtualizedMessageList only needs `phase` (to keep auto-follow alive through
 * the `flushing` tail), so it subscribes here instead: getSnapshot returns the
 * phase string, and React's Object.is check bails unless the phase actually
 * transitions — a few times per turn instead of every frame.
 */
function getPhaseSnapshot(): StreamDebugInfo['phase'] {
    return _state.phase;
}

export function useStreamPhase(): StreamDebugInfo['phase'] {
    return useSyncExternalStore(subscribe, getPhaseSnapshot, getPhaseSnapshot);
}
