import type { BrowserTab, WorkspaceBrowserState } from '@/atoms/browserTabs';

/**
 * Pinned in-app browser tabs, kept per workspace across an app relaunch.
 *
 * A browser tab lives in the jotai atom for the life of the process, and the
 * dock's session record (lib/dockSession.ts) brings it back once after a
 * restart — but only when the dock was left open, and only on the first visit.
 * A pinned tab is a stronger promise: the person marked the page as one to
 * keep, so it comes back in that workspace's strip every time the browser is
 * seeded, after a close, an update, a relaunch (Been). Pinned tabs sit at the
 * front of the strip and have no close control, the way every browser does it.
 */

export const BROWSER_PINS_STORAGE_KEY = 'alma:browser-pinned-tabs';
export const MAX_BROWSER_PINS = 16;

export interface PinnedBrowserTab {
    url: string;
    title: string;
    /** Browser environment; unset is the default. The same page can be pinned once per environment. */
    envId?: string;
}

function pinKey(t: { url: string; envId?: string }): string {
    return `${t.envId ?? ''}\u0000${t.url}`;
}

type Store = Record<string, PinnedBrowserTab[]>;

function readStore(storage: Storage): Store {
    try {
        const raw = storage.getItem(BROWSER_PINS_STORAGE_KEY);
        const parsed: unknown = raw ? JSON.parse(raw) : {};
        return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as Store) : {};
    } catch {
        return {};
    }
}

function writeStore(storage: Storage, store: Store): void {
    try {
        if (Object.keys(store).length === 0) storage.removeItem(BROWSER_PINS_STORAGE_KEY);
        else storage.setItem(BROWSER_PINS_STORAGE_KEY, JSON.stringify(store));
    } catch {
        // Storage full / unavailable: the pins will not survive this process.
    }
}

function sanitize(list: unknown): PinnedBrowserTab[] {
    if (!Array.isArray(list)) return [];
    const seen = new Set<string>();
    const out: PinnedBrowserTab[] = [];
    for (const item of list) {
        const t = item as Partial<PinnedBrowserTab> | null;
        if (!t || typeof t.url !== 'string' || !t.url) continue;
        const envId = typeof t.envId === 'string' && t.envId ? t.envId : undefined;
        const key = pinKey({ url: t.url, envId });
        if (seen.has(key)) continue;
        seen.add(key);
        out.push(
            envId ? { url: t.url, title: typeof t.title === 'string' ? t.title : '', envId } : { url: t.url, title: typeof t.title === 'string' ? t.title : '' }
        );
        if (out.length >= MAX_BROWSER_PINS) break;
    }
    return out;
}

/** The pins a workspace's strip must contain. */
export function readPinnedBrowserTabs(storage: Storage | null | undefined, workspaceId: string): PinnedBrowserTab[] {
    if (!storage) return [];
    return sanitize(readStore(storage)[workspaceId]);
}

/** Remember the pinned subset of a workspace's strip. No pins clears the workspace's record. */
export function writePinnedBrowserTabs(storage: Storage | null | undefined, workspaceId: string, tabs: readonly BrowserTab[]): void {
    if (!storage) return;
    const pins = sanitize(tabs.filter(t => t.pinned && t.url).map(t => ({ url: t.url, title: t.title, envId: t.envId })));
    const store = readStore(storage);
    const current = sanitize(store[workspaceId]);
    if (current.length === pins.length && current.every((p, i) => p.url === pins[i].url && p.title === pins[i].title && p.envId === pins[i].envId)) return;
    if (pins.length === 0) delete store[workspaceId];
    else store[workspaceId] = pins;
    writeStore(storage, store);
}

function pinnedTab(pin: PinnedBrowserTab, makeId: () => string): BrowserTab {
    const tab: BrowserTab = { id: makeId(), url: pin.url, title: pin.title, canGoBack: false, canGoForward: false, loading: true, pinned: true };
    return pin.envId ? { ...tab, envId: pin.envId } : tab;
}

/**
 * Give a strip its pins: every remembered pin that is not open yet is added
 * as a pinned tab, and the pinned tabs are moved to the front. An empty strip
 * (the browser's first seed in this workspace) gets the pins plus the blank
 * tab that every strip starts with, showing the first pinned page. A strip
 * that already holds every pin comes back as the same object.
 */
export function withPinnedTabs(
    state: WorkspaceBrowserState | undefined,
    pins: readonly PinnedBrowserTab[],
    makeId: () => string,
    blank: () => BrowserTab
): WorkspaceBrowserState {
    const cur = state ?? { tabs: [], activeTabId: '' };
    const open = new Set(cur.tabs.map(pinKey));
    const missing = pins.filter(p => !open.has(pinKey(p))).map(p => pinnedTab(p, makeId));
    if (cur.tabs.length === 0) {
        const seed = blank();
        const tabs = [...missing, seed];
        return { tabs, activeTabId: (missing[0] ?? seed).id };
    }
    if (missing.length === 0 && isPinnedFirst(cur.tabs)) return cur;
    return { ...cur, tabs: orderPinnedFirst([...cur.tabs, ...missing]) };
}

function isPinnedFirst(tabs: readonly BrowserTab[]): boolean {
    let seenUnpinned = false;
    for (const t of tabs) {
        if (t.pinned && seenUnpinned) return false;
        if (!t.pinned) seenUnpinned = true;
    }
    return true;
}

/** Pinned tabs first, each group in its existing order. */
export function orderPinnedFirst(tabs: readonly BrowserTab[]): BrowserTab[] {
    return [...tabs.filter(t => t.pinned), ...tabs.filter(t => !t.pinned)];
}

/**
 * Pin or unpin one tab. A newly pinned tab joins the end of the pinned group;
 * an unpinned one lands at the head of the unpinned group — both as Chrome
 * does, so the tab stays next to where the eye last saw it.
 */
export function setTabPinned(state: WorkspaceBrowserState, tabId: string, pinned: boolean): WorkspaceBrowserState {
    const tab = state.tabs.find(t => t.id === tabId);
    if (!tab || !!tab.pinned === pinned) return state;
    const rest = state.tabs.filter(t => t.id !== tabId);
    // Pinning is the person claiming the page: an agent tab that gets pinned
    // stops being the agent's working tab (see isUserOwnedTab).
    const updated: BrowserTab = pinned ? { ...tab, pinned: true, origin: 'user' } : { ...tab, pinned: undefined };
    // Both moves land on the seam between the two groups.
    return {
        ...state,
        tabs: [...rest.filter(t => t.pinned), updated, ...rest.filter(t => !t.pinned)],
        agentTabId: pinned && state.agentTabId === tabId ? undefined : state.agentTabId,
    };
}

/** Forget every workspace's pins in a deleted environment. */
export function dropPinsInEnvironment(storage: Storage | null | undefined, envId: string): void {
    if (!storage) return;
    const store = readStore(storage);
    let changed = false;
    for (const ws of Object.keys(store)) {
        const pins = sanitize(store[ws]);
        const kept = pins.filter(p => p.envId !== envId);
        if (kept.length === pins.length) continue;
        changed = true;
        if (kept.length === 0) delete store[ws];
        else store[ws] = kept;
    }
    if (changed) writeStore(storage, store);
}

function localStorageOrNull(): Storage | null {
    try {
        return typeof window !== 'undefined' ? window.localStorage : null;
    } catch {
        return null;
    }
}

export function loadPinnedBrowserTabs(workspaceId: string): PinnedBrowserTab[] {
    return readPinnedBrowserTabs(localStorageOrNull(), workspaceId);
}

export function persistPinnedBrowserTabs(workspaceId: string, tabs: readonly BrowserTab[]): void {
    writePinnedBrowserTabs(localStorageOrNull(), workspaceId, tabs);
}

export function forgetPinsInEnvironment(envId: string): void {
    dropPinsInEnvironment(localStorageOrNull(), envId);
}
