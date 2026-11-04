import { useEffect, useRef } from 'react';

/**
 * A pane picked in the sidebar (by a click, or Enter on its row) should be
 * ready to type into: its chat's composer, or its terminal. The sidebar asks
 * here; the pane's view takes the ask when it mounts, or at once when that
 * pane is already open. Only a pick asks, so a pane opened any other way
 * (a link, a reload, a notification) leaves focus where it was.
 */

/** An ask the view never comes to take is dropped, so a slow pane can't grab focus long after. */
export const FOCUS_REQUEST_TTL_MS = 5000;

let pending: { paneID: string; at: number } | null = null;
const listeners = new Set<() => void>();

export function requestPaneFocus(paneID: string, now = Date.now()) {
    pending = { paneID, at: now };
    for (const l of listeners) l();
}

/** Whether there is a fresh ask for this pane, used up by taking it. */
export function takePaneFocus(paneID: string, now = Date.now()): boolean {
    if (!pending) return false;
    if (now - pending.at > FOCUS_REQUEST_TTL_MS) {
        pending = null;
        return false;
    }
    if (pending.paneID !== paneID) return false;
    pending = null;
    return true;
}

/** A field someone may be typing in, which a pane switch must not take focus from. */
export function isTextEntry(el: Element | null): boolean {
    if (!el) return false;
    if ((el as HTMLElement).isContentEditable) return true;
    const tag = el.tagName;
    if (tag === 'TEXTAREA') return true;
    if (tag !== 'INPUT') return false;
    const type = ((el as HTMLInputElement).type || 'text').toLowerCase();
    return !['button', 'checkbox', 'radio', 'range', 'color', 'file', 'submit', 'reset', 'image', 'hidden'].includes(type);
}

/** Focuses `target` unless focus sits in another text field. */
export function focusUnlessTyping(target: HTMLElement | null, active: Element | null = document.activeElement) {
    if (!target || target === active) return;
    if (active && isTextEntry(active)) return;
    target.focus({ preventScroll: true });
}

/** Calls `focus` when the sidebar asks for this pane, on mount or while it is open. */
export function usePaneFocusRequest(paneID: string, focus: () => void, enabled = true) {
    const latest = useRef(focus);
    latest.current = focus;
    useEffect(() => {
        if (!enabled) return;
        const take = () => {
            if (!takePaneFocus(paneID)) return;
            // After the view's own layout (and a crossfade's first frame).
            requestAnimationFrame(() => latest.current());
        };
        take();
        listeners.add(take);
        return () => {
            listeners.delete(take);
        };
    }, [paneID, enabled]);
}
