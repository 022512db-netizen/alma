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
    /**
     * Kept at the front of the strip, not closable there, and remembered per
     * workspace across relaunches (lib/browserTabPins.ts).
     */
    pinned?: boolean;
    /**
     * The browser environment (lib/browserEnvironments.ts) whose cookies and
     * storage the tab uses; unset is the default environment. Fixed once the
     * tab's page has loaded — a mounted <webview> cannot change partition — so
     * "open in another environment" opens a new tab instead.
     */
    envId?: string;
}

export interface WorkspaceBrowserState {
    tabs: BrowserTab[];
    activeTabId: string;
    /**
     * The tab the agent was given to browse in. While it exists it is the tab
     * bound to `alma iab` — not the active one — so the agent's navigation and
     * clicks land there even when the user is reading another tab. Cleared when
     * the tab is closed; the active tab is bound again then.
     */
    agentTabId?: string;
}

/** Per-workspace browser tab state. Empty until the panel seeds a first tab. */
export const browserTabsAtom = atom<Record<string, WorkspaceBrowserState>>({});

/**
 * Workspaces (most recent last) whose agent tab must stay alive while another
 * workspace is on screen: an agent in a background thread browses in its own
 * sidebar tab, which BackgroundAgentBrowsers keeps mounted (and bound to
 * `alma iab`) until the user switches to that workspace. Capped so a long
 * session doesn't keep a webview alive for every workspace it touched.
 */
export const agentBrowsingWorkspacesAtom = atom<string[]>([]);
export const MAX_BACKGROUND_AGENT_BROWSERS = 4;

export function withAgentBrowsingWorkspace(list: string[], workspaceId: string): string[] {
    return [...list.filter(w => w !== workspaceId), workspaceId].slice(-MAX_BACKGROUND_AGENT_BROWSERS);
}

/**
 * A background thread's agent starts browsing: its workspace gets a fresh
 * agent tab in front (it is not on screen, so nobody is reading there). The
 * agent's previous tab, if any, is replaced rather than piling up — only one
 * of a workspace's tabs is ever the agent's.
 */
export function openUrlForBackgroundAgent(state: WorkspaceBrowserState | undefined, url: string, envId?: string): WorkspaceBrowserState {
    const cur = state ?? { tabs: [], activeTabId: '' };
    const old = cur.tabs.find(t => t.id === cur.agentTabId && t.origin === 'agent' && !t.pinned);
    const rest = old ? { ...cur, tabs: cur.tabs.filter(t => t.id !== old.id), agentTabId: undefined } : cur;
    return openUrlForAgent(rest, url, { userReading: false, envId }).state;
}

let tabSeq = 0;
/** Generate a process-unique tab id (avoids Math.random / Date.now in hot paths). */
export function makeTabId(): string {
    tabSeq += 1;
    return `tab-${tabSeq}`;
}

/** A blank "new tab" with no URL yet. */
export function makeBlankTab(envId?: string): BrowserTab {
    const tab: BrowserTab = { id: makeTabId(), url: '', title: '', canGoBack: false, canGoForward: false, loading: false };
    return envId ? { ...tab, envId } : tab;
}

/** The environment id for a tab: unset means the default environment. */
function envField(envId: string | undefined): string | undefined {
    return envId && envId !== 'default' ? envId : undefined;
}

/**
 * "Open in environment": the page opens again in a new tab right after the
 * original, in the other environment (a loaded tab's partition is fixed), and
 * comes to the front. A blank tab simply switches environment.
 */
export function openTabInEnvironment(state: WorkspaceBrowserState, tabId: string, envId: string | undefined): WorkspaceBrowserState {
    const idx = state.tabs.findIndex(t => t.id === tabId);
    if (idx < 0) return state;
    const src = state.tabs[idx];
    const env = envField(envId);
    if (!src.url) {
        return { ...state, tabs: state.tabs.map(t => (t.id === tabId ? { ...t, envId: env } : t)), activeTabId: tabId };
    }
    const tab: BrowserTab = { ...makeBlankTab(env), url: src.url, title: src.title, loading: true, origin: 'user' };
    return { ...state, tabs: [...state.tabs.slice(0, idx + 1), tab, ...state.tabs.slice(idx + 1)], activeTabId: tab.id };
}

/** Close every tab of a deleted environment, keeping at least one (blank) tab. */
export function closeEnvironmentTabs(state: WorkspaceBrowserState, envId: string, blank: () => BrowserTab = makeBlankTab): WorkspaceBrowserState {
    if (!state.tabs.some(t => t.envId === envId)) return state;
    const tabs = state.tabs.filter(t => t.envId !== envId);
    if (tabs.length === 0) {
        const seed = blank();
        return { tabs: [seed], activeTabId: seed.id };
    }
    const activeTabId = tabs.some(t => t.id === state.activeTabId) ? state.activeTabId : tabs[tabs.length - 1].id;
    const agentTabId = tabs.some(t => t.id === state.agentTabId) ? state.agentTabId : undefined;
    return agentTabId ? { ...state, tabs, activeTabId, agentTabId } : { tabs, activeTabId };
}

/**
 * Open a URL in a workspace's tab set: the blank "New tab" (the active one
 * first, else any) takes it, otherwise a tab is appended. The blank tab is
 * the seed every browser panel starts with; opening links beside it forever
 * left it empty (Been), when it was the obvious place for the first page.
 */
export function openUrlInTabs(state: WorkspaceBrowserState | undefined, url: string, origin: BrowserTab['origin']): WorkspaceBrowserState {
    const cur = state ?? { tabs: [], activeTabId: '' };
    const active = cur.tabs.find(t => t.id === cur.activeTabId);
    const blank = active && !active.url ? active : cur.tabs.find(t => !t.url);
    if (blank) {
        return { tabs: cur.tabs.map(t => (t.id === blank.id ? { ...t, url, loading: true, origin } : t)), activeTabId: blank.id };
    }
    const tab: BrowserTab = { ...makeBlankTab(), url, loading: true, origin };
    return { tabs: [...cur.tabs, tab], activeTabId: tab.id };
}

/**
 * Give the agent a tab to browse in. The blank active tab takes it (it is the
 * seed every panel starts with, and nothing is lost). Otherwise, if the user
 * is reading a page of their own in the active tab (`userReading`: the
 * browser panel is on screen), the agent's tab is added BEHIND it —
 * `background` — and the active tab is left alone (Been: Alma took over the
 * site he was reading to do her own searching). Only when the active tab is
 * the agent's own or blank, or nobody is looking, does the new tab come to
 * the front.
 */
/**
 * Does this tab belong to the person, so the agent must not load its own URL
 * over it? Any page the agent did not open — and any PINNED page, whoever
 * opened it: pinning is the person saying "keep this one" (Been: Alma ran her
 * searches in the pinned tab he was keeping, because the agent had opened it
 * once and it never stopped counting as hers).
 */
export function isUserOwnedTab(tab: BrowserTab | undefined): boolean {
    return !!tab?.url && (tab.origin !== 'agent' || !!tab.pinned);
}

/**
 * The person took a tab over — pinned it or typed a URL into it: it becomes
 * theirs, and if it was the agent's working tab the agent lets go of it and
 * gets a fresh one next time it browses.
 */
export function claimTabForUser(state: WorkspaceBrowserState, tabId: string, patch: Partial<BrowserTab> = {}): WorkspaceBrowserState {
    const tab = state.tabs.find(t => t.id === tabId);
    if (!tab) return state;
    return {
        ...state,
        tabs: state.tabs.map(t => (t.id === tabId ? { ...t, ...patch, origin: 'user' as const } : t)),
        agentTabId: state.agentTabId === tabId ? undefined : state.agentTabId,
    };
}

export function openUrlForAgent(
    state: WorkspaceBrowserState | undefined,
    url: string,
    options: { userReading: boolean; envId?: string }
): { state: WorkspaceBrowserState; background: boolean } {
    const cur = state ?? { tabs: [], activeTabId: '' };
    const envId = envField(options.envId);
    const active = cur.tabs.find(t => t.id === cur.activeTabId);
    if (active && !active.url) {
        return {
            state: {
                ...cur,
                tabs: cur.tabs.map(t => (t.id === active.id ? { ...t, url, loading: true, origin: 'agent' as const, envId } : t)),
                agentTabId: active.id,
            },
            background: false,
        };
    }
    const userReading = options.userReading && isUserOwnedTab(active);
    const blank = cur.tabs.find(t => !t.url);
    if (blank) {
        return {
            state: {
                ...cur,
                tabs: cur.tabs.map(t => (t.id === blank.id ? { ...t, url, loading: true, origin: 'agent' as const, envId } : t)),
                activeTabId: userReading ? cur.activeTabId : blank.id,
                agentTabId: blank.id,
            },
            background: userReading,
        };
    }
    const tab: BrowserTab = { ...makeBlankTab(envId), url, loading: true, origin: 'agent' };
    return {
        state: { ...cur, tabs: [...cur.tabs, tab], activeTabId: userReading ? cur.activeTabId : tab.id, agentTabId: tab.id },
        background: userReading,
    };
}

/**
 * A page asked for a popup (target="_blank" / window.open), or the person
 * Cmd/Ctrl+clicked or middle-clicked a link. Like a browser, the new tab opens
 * right after the opener; it belongs to whoever owns the opener tab, so a link
 * clicked in the agent's tab stays an agent tab and one clicked by the user
 * stays the user's, and it shares the opener's environment (a sign-in popup
 * must see the opener's cookies). Unknown opener → appended at the end.
 *
 * `background` is the browser's Cmd/Ctrl+click: the tab is added beside the
 * opener but the opener stays in front, so a same-site link can be queued for
 * later without leaving the page being read (Been). A popup, or
 * Cmd/Ctrl+Shift+click, comes to the front.
 */
export function openPopupFromTab(
    state: WorkspaceBrowserState | undefined,
    openerTabId: string | undefined,
    url: string,
    options: { background?: boolean } = {}
): WorkspaceBrowserState {
    const cur = state ?? { tabs: [], activeTabId: '' };
    const idx = openerTabId ? cur.tabs.findIndex(t => t.id === openerTabId) : -1;
    const opener = idx >= 0 ? cur.tabs[idx] : undefined;
    const tab: BrowserTab = { ...makeBlankTab(opener?.envId), url, loading: true, origin: opener?.origin };
    const tabs = idx >= 0 ? [...cur.tabs.slice(0, idx + 1), tab, ...cur.tabs.slice(idx + 1)] : [...cur.tabs, tab];
    const stayBehind = options.background && cur.tabs.some(t => t.id === cur.activeTabId);
    return { ...cur, tabs, activeTabId: stayBehind ? cur.activeTabId : tab.id };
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
