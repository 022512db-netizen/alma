import { atom } from 'jotai';

/**
 * One-shot Appshot capture payload that just arrived from the main process.
 * Set by `useAppshotShortcut()` (mounted once at the app root), consumed once
 * by the active chat page which adds the screenshot as a composer attachment
 * and prepends the AX text outline to the input field, then resets to null
 * so navigating away and back doesn't re-fire.
 *
 * Mirror of Codex's `onAddAppshotContext` payload, shape kept intentionally
 * close so analytics / debugging can cross-reference without translation.
 */
export interface PendingAppshot {
    requestId: string;
    imagePath: string;
    width: number;
    height: number;
    scaleFactor: number;
    axText: string;
    app: {
        bundleIdentifier: string | null;
        name: string;
        pid: number;
        windowId: number | null;
        windowTitle: string | null;
        windowFrame: { x: number; y: number; width: number; height: number } | null;
        iconDataURL: string | null;
    };
    // Renderer-local: monotonic token so consumers can detect a fresh
    // payload even if the requestId happens to repeat.
    token: number;
}

export const pendingAppshotAtom = atom<PendingAppshot | null>(null);

/**
 * Light status atom for the overlay UI: starting → fired/failed → idle.
 * Lifecycle is set up by useAppshotShortcut so anywhere in the renderer
 * can subscribe (e.g. the flying animation, status pill in the status bar).
 */
export type AppshotPhase = 'idle' | 'starting' | 'success' | 'failed';
export const appshotPhaseAtom = atom<{ phase: AppshotPhase; requestId: string | null; reason?: string }>({
    phase: 'idle',
    requestId: null,
});

let nextToken = 1;
export function nextAppshotToken(): number {
    return nextToken++;
}
