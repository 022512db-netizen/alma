import { useSyncExternalStore } from 'react';
import { NavigationType } from 'react-router-dom';

/**
 * Browser-style back/forward for the hash router.
 *
 * The router keeps its history in the window, where a renderer cannot read
 * it: `history.length` counts entries but says nothing about where the
 * cursor is, so a "forward" control has nothing to enable itself on. This
 * mirrors the stack from the router's own signals — each location carries a
 * unique key and the navigation type says whether it was pushed, replaced,
 * or reached by moving the cursor (POP) — and exposes the cursor position
 * for the ←/→ controls in the title bar. One store for the window: Layout
 * remounts per route, so the ledger lives here rather than in a component.
 */
export interface HistoryEntry {
    key: string;
    /** pathname + search + hash, as the router reports them. */
    path: string;
}

export interface HistoryLedger {
    entries: HistoryEntry[];
    index: number;
    /** window.history.length as of the last arrival. */
    length: number;
}

export const EMPTY_LEDGER: HistoryLedger = { entries: [], index: -1, length: 0 };

const same = (a: HistoryEntry, b: HistoryEntry) => a.key === b.key && a.path === b.path;

/**
 * Keys are unique only for navigations the router made itself. Setting
 * location.hash by hand (window bridges, deep links) pushes a browser entry
 * with no state, which the router reads back as the "default" key — so an
 * entry is identified by key and path together. Such a push and a cursor
 * move both arrive as POP; window.history.length tells them apart (a push
 * changes it, a move never does), and a move resolves to the matching entry
 * nearest the cursor, back first, as browsers move that way more often.
 */
function nearestMatch(entries: HistoryEntry[], index: number, entry: HistoryEntry): number {
    for (let d = 1; d < entries.length; d++) {
        if (index - d >= 0 && same(entries[index - d], entry)) return index - d;
        if (index + d < entries.length && same(entries[index + d], entry)) return index + d;
    }
    return -1;
}

/** Next ledger after the router reports `entry` arriving via `type`. */
export function recordNavigation(ledger: HistoryLedger, type: NavigationType, entry: HistoryEntry, historyLength: number): HistoryLedger {
    const { entries, index } = ledger;
    const current = entries[index];
    // Effects run twice under StrictMode; the same arrival must not double up.
    if (current && same(current, entry)) return ledger;
    // The page the window is already on: installSamePagePushGuard turned
    // the browser's push into a replace, so the ledger does the same.
    const replace = type === NavigationType.Replace || (type === NavigationType.Push && current?.path === entry.path);
    if (type === NavigationType.Pop && current && historyLength === ledger.length) {
        const at = nearestMatch(entries, index, entry);
        if (at >= 0) return { entries, index: at, length: historyLength };
        // Nothing like it on the ledger: a hand-set hash. The browser pushed
        // it, so do we.
    }
    if (replace && current) {
        const next = entries.slice();
        next[index] = entry;
        return { entries: next, index, length: historyLength };
    }
    return { entries: [...entries.slice(0, index + 1), entry], index: index + 1, length: historyLength };
}

/**
 * Pushing the location the window is already at — a "Go to thread" button
 * clicked twice, the current thread picked again in a sidebar — would give
 * the browser a second entry for the same page, and ← would then have to be
 * pressed once per click to get anywhere. One page, one entry: the router
 * pushes through history.pushState, so that is where such a push becomes a
 * replace. Returns the uninstaller.
 */
export function installSamePagePushGuard(win: Window = window): () => void {
    const h = win.history;
    const pushState = h.pushState;
    h.pushState = function (state: unknown, unused: string, url?: string | URL | null) {
        if (url != null && new URL(String(url), win.location.href).href === win.location.href) {
            // The router stamped this state with its next index; keep it at
            // the current one, as no entry is being added.
            const idx: unknown = (h.state as { idx?: unknown } | null)?.idx;
            const next = state && typeof state === 'object' && typeof idx === 'number' ? { ...state, idx } : state;
            h.replaceState(next, unused, url);
            return;
        }
        pushState.call(h, state, unused, url);
    };
    return () => {
        h.pushState = pushState;
    };
}

export function backEntry(ledger: HistoryLedger): HistoryEntry | null {
    return ledger.index > 0 ? ledger.entries[ledger.index - 1] : null;
}

export function forwardEntry(ledger: HistoryLedger): HistoryEntry | null {
    return ledger.index >= 0 && ledger.index < ledger.entries.length - 1 ? ledger.entries[ledger.index + 1] : null;
}

const THREAD_ROUTE = /^\/chat\/([^/?#]+)/;

/** Thread id of a `/chat/:threadId` pathname, else null. */
export function threadIdOfPath(pathname: string): string | null {
    const match = THREAD_ROUTE.exec(pathname);
    if (!match) return null;
    try {
        return decodeURIComponent(match[1]);
    } catch {
        return match[1];
    }
}

let ledger: HistoryLedger = EMPTY_LEDGER;
const listeners = new Set<() => void>();

export const navigationHistory = {
    get: () => ledger,
    record(type: NavigationType, entry: HistoryEntry, historyLength: number) {
        const next = recordNavigation(ledger, type, entry, historyLength);
        if (next === ledger) return;
        ledger = next;
        listeners.forEach(fn => fn());
    },
    subscribe(fn: () => void) {
        listeners.add(fn);
        return () => {
            listeners.delete(fn);
        };
    },
    /** Test seam. */
    reset() {
        ledger = EMPTY_LEDGER;
        listeners.forEach(fn => fn());
    },
};

export function useNavigationHistory(): HistoryLedger {
    return useSyncExternalStore(navigationHistory.subscribe, navigationHistory.get, navigationHistory.get);
}
