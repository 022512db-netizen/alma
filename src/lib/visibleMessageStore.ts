import { useSyncExternalStore } from 'react';

/**
 * Isolated store for "which message is currently centered in the viewport",
 * used only to highlight the active turn in the ConversationTimeline.
 *
 * This deliberately lives OUTSIDE Chat's React state. Scrolling updates the
 * visible message ~10×/second; if that were Chat state, every scroll tick would
 * re-render all of Chat (2400+ lines) and cascade into the composer, prompt
 * picker, command palette, etc. — a measured scroll-jank source. With an
 * external store, only the timeline (which subscribes here) re-renders on scroll.
 */
let _id: string | null = null;
const listeners = new Set<() => void>();

export function setVisibleMessageId(id: string | null): void {
    if (id === _id) return; // bail on no-op so subscribers don't re-render needlessly
    _id = id;
    listeners.forEach(l => l());
}

export function getVisibleMessageId(): string | null {
    return _id;
}

function subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
}

/** Subscribe to the current visible message id. Re-renders only when it changes. */
export function useVisibleMessageId(): string | null {
    return useSyncExternalStore(subscribe, getVisibleMessageId, getVisibleMessageId);
}
