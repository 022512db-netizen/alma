import { atom } from 'jotai';

/**
 * Multi-tab state for the artifact sidebar's in-app browser (the "Browser"
 * panel). Kept in a jotai atom — not PreviewContainer local state — so tabs
 * survive the panel unmounting when the sidebar closes or the user switches to
 * another sidebar tab (PreviewContainer is not kept mounted). State is keyed by
 * workspaceId so each workspace has its own independent set of tabs.
 *
 * Only metadata lives here. The live <webview> elements are owned by
 * PreviewContainer; on remount they are recreated from each tab's `url`, so a
 * closed-and-reopened panel restores the same tabs (session-restore semantics,
 * losing only in-page scroll/history).
 */

export interface BrowserTab {
    /** Stable client id (also the <webview> React key). */
    id: string;
    /** Current committed URL, or '' for a fresh "new tab". */
    url: string;
    /** Document title, for the tab strip label. Falls back to the hostname. */
    title: string;
    canGoBack: boolean;
    canGoForward: boolean;
    loading: boolean;
    /** Who opened the tab — 'agent' tabs get a subtle marker in the strip. */
    origin?: 'user' | 'agent';
}

export interface WorkspaceBrowserState {
    tabs: BrowserTab[];
    activeTabId: string;
}

/** Per-workspace browser tab state. Empty until the panel seeds a first tab. */
export const browserTabsAtom = atom<Record<string, WorkspaceBrowserState>>({});

let tabSeq = 0;
/** Generate a process-unique tab id (avoids Math.random / Date.now in hot paths). */
export function makeTabId(): string {
    tabSeq += 1;
    return `tab-${tabSeq}`;
}

/** A blank "new tab" with no URL yet. */
export function makeBlankTab(): BrowserTab {
    return { id: makeTabId(), url: '', title: '', canGoBack: false, canGoForward: false, loading: false };
}

/** A short, human label for a tab: its title, else the URL hostname, else "New tab". */
export function tabLabel(tab: BrowserTab): string {
    if (tab.title.trim()) return tab.title.trim();
    if (tab.url) {
        try {
            return new URL(tab.url).hostname || tab.url;
        } catch {
            return tab.url;
        }
    }
    return 'New tab';
}
