import { useSyncExternalStore } from 'react';
import { getScrollDebugEnabled } from '@/hooks/useScrollDebugEnabled';

export interface ScrollDebugEntry {
    /** Monotonic timestamp (ms) */
    t: number;
    /** What happened */
    action: string;
    /** Who/what triggered it */
    trigger: string;
    /** Current scroll offset (px) */
    offset: number;
    /** Total scroll size (px) */
    size: number;
    /** Viewport height (px) */
    viewport: number;
    /** Distance from bottom (px) */
    bottom: number;
    /** isAtBottom state */
    atBottom: boolean;
    /** isScrolling state */
    scrolling: boolean;
    /** isLoading / isGenerating */
    generating: boolean;
}

export interface ScrollDebugState {
    /** Current scroll offset */
    scrollOffset: number;
    /** Total scrollable size */
    scrollSize: number;
    /** Viewport height */
    viewportSize: number;
    /** Distance from bottom */
    distanceFromBottom: number;
    /** Whether considered "at bottom" */
    isAtBottom: boolean;
    /** Whether currently scrolling */
    isScrolling: boolean;
    /** Whether AI is generating */
    isGenerating: boolean;
    /** Recent event log */
    log: ScrollDebugEntry[];
}

const MAX_LOG_ENTRIES = 80;

let _state: ScrollDebugState = {
    scrollOffset: 0,
    scrollSize: 0,
    viewportSize: 0,
    distanceFromBottom: 0,
    isAtBottom: true,
    isScrolling: false,
    isGenerating: false,
    log: [],
};

const _listeners = new Set<() => void>();

function notify() {
    _listeners.forEach(fn => fn());
}

/** Update current scroll metrics (called on every scroll event) */
export function updateScrollMetrics(metrics: {
    scrollOffset: number;
    scrollSize: number;
    viewportSize: number;
    isAtBottom: boolean;
    isScrolling: boolean;
    isGenerating: boolean;
}) {
    _state = {
        ..._state,
        scrollOffset: metrics.scrollOffset,
        scrollSize: metrics.scrollSize,
        viewportSize: metrics.viewportSize,
        distanceFromBottom: metrics.scrollSize - metrics.scrollOffset - metrics.viewportSize,
        isAtBottom: metrics.isAtBottom,
        isScrolling: metrics.isScrolling,
        isGenerating: metrics.isGenerating,
    };
    notify();
}

/** Log a scroll debug event */
export function logScrollEvent(
    action: string,
    trigger: string,
    extra?: Partial<Pick<ScrollDebugEntry, 'offset' | 'size' | 'viewport' | 'bottom' | 'atBottom' | 'scrolling' | 'generating'>>
) {
    if (!getScrollDebugEnabled()) return;

    const entry: ScrollDebugEntry = {
        t: performance.now(),
        action,
        trigger,
        offset: extra?.offset ?? _state.scrollOffset,
        size: extra?.size ?? _state.scrollSize,
        viewport: extra?.viewport ?? _state.viewportSize,
        bottom: extra?.bottom ?? _state.distanceFromBottom,
        atBottom: extra?.atBottom ?? _state.isAtBottom,
        scrolling: extra?.scrolling ?? _state.isScrolling,
        generating: extra?.generating ?? _state.isGenerating,
    };

    const newLog = [..._state.log, entry];
    if (newLog.length > MAX_LOG_ENTRIES) {
        newLog.splice(0, newLog.length - MAX_LOG_ENTRIES);
    }
    _state = { ..._state, log: newLog };
    notify();
}

/** Clear the scroll debug log */
export function clearScrollLog() {
    _state = { ..._state, log: [] };
    notify();
}

// ---- React integration via useSyncExternalStore ----

function subscribe(listener: () => void) {
    _listeners.add(listener);
    return () => _listeners.delete(listener);
}

function getSnapshot() {
    return _state;
}

/** Hook to read current scroll debug state */
export function useScrollDebugState(): ScrollDebugState {
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}
