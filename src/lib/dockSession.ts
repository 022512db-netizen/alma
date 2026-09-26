import type { BrowserTab, WorkspaceBrowserState } from '@/atoms/browserTabs';
import type { ArtifactSidebarTab } from '@/contexts/artifactWorkspaceContextDef';

/**
 * The artifact dock's per-thread work state, kept across an app relaunch.
 *
 * Until now everything the dock showed lived in memory: which tab, which file
 * was open in Files, the in-app browser's tabs (a jotai atom). An in-app
 * update restarts the process, and the thread the person was working in came
 * back with a closed, empty dock (Been). This module remembers, per thread,
 * what the dock showed while it was open, and lets the FIRST visit to that
 * thread in a new process put it back — open, same tab, same file, same
 * pages.
 *
 * Only the first visit per process restores: inside a session the rule
 * "switching threads closes the dock, a pinned thread reopens it" stands
 * (see ArtifactWorkspaceContext), and the browser tabs already survive in the
 * atom. So a thread is marked `touched` the moment its state is saved or
 * restored in this process, and a touched thread is never restored again
 * until the next launch.
 *
 * A record is written while the dock is open on a thread and DROPPED when the
 * person closes the dock there: a closed dock is a decision, and it must not
 * spring back open after the next update. Leaving the thread with the dock
 * open keeps the record.
 */

export interface DockSession {
    workspaceId: string;
    activeTab: ArtifactSidebarTab;
    selectedFilePath: string | null;
    /** Browser tabs by URL only; ids are per-process and are re-minted on restore. */
    browserTabs: Array<{ url: string; title: string; origin?: BrowserTab['origin']; pinned?: boolean; envId?: string }>;
    /** Index into `browserTabs`, or -1 when none/blank was active. */
    activeBrowserTab: number;
    savedAt: number;
}

export const DOCK_SESSIONS_STORAGE_KEY = 'alma:artifact-dock-sessions';
/** Threads remembered at most; the oldest `savedAt` is evicted first. */
export const MAX_DOCK_SESSIONS = 100;

type Store = Record<string, DockSession>;

function readStore(storage: Storage): Store {
    try {
        const raw = storage.getItem(DOCK_SESSIONS_STORAGE_KEY);
        const parsed: unknown = raw ? JSON.parse(raw) : {};
        return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as Store) : {};
    } catch {
        return {};
    }
}

function writeStore(storage: Storage, store: Store): void {
    try {
        storage.setItem(DOCK_SESSIONS_STORAGE_KEY, JSON.stringify(store));
    } catch {
        // Storage full / unavailable: the dock simply will not resume.
    }
}

/** Evict the oldest records beyond the cap. Exported for tests. */
export function capSessions(store: Store, max = MAX_DOCK_SESSIONS): Store {
    const ids = Object.keys(store);
    if (ids.length <= max) return store;
    const keep = ids.sort((a, b) => store[b].savedAt - store[a].savedAt).slice(0, max);
    return Object.fromEntries(keep.map(id => [id, store[id]]));
}

/** Reduce the live browser atom state to what is worth keeping. */
export function snapshotBrowserTabs(state: WorkspaceBrowserState | undefined): Pick<DockSession, 'browserTabs' | 'activeBrowserTab'> {
    const tabs = (state?.tabs ?? []).filter(t => !!t.url);
    const active = state?.tabs.find(t => t.id === state.activeTabId);
    const activeBrowserTab = active?.url ? tabs.findIndex(t => t.id === active.id) : -1;
    return {
        browserTabs: tabs.map(t => ({ url: t.url, title: t.title, origin: t.origin, pinned: t.pinned || undefined, envId: t.envId })),
        activeBrowserTab,
    };
}

/**
 * Rebuild atom state for a workspace from a record. `makeId` mints the
 * per-process tab ids. Returns undefined when nothing was saved, so a caller
 * can leave the atom alone.
 */
export function restoreBrowserTabs(session: Pick<DockSession, 'browserTabs' | 'activeBrowserTab'>, makeId: () => string): WorkspaceBrowserState | undefined {
    if (session.browserTabs.length === 0) return undefined;
    const tabs: BrowserTab[] = session.browserTabs.map(t => ({
        id: makeId(),
        url: t.url,
        title: t.title,
        canGoBack: false,
        canGoForward: false,
        loading: true,
        origin: t.origin,
        pinned: t.pinned || undefined,
        envId: typeof t.envId === 'string' ? t.envId : undefined,
    }));
    const active = tabs[session.activeBrowserTab] ?? tabs[tabs.length - 1];
    // The agent's own tab stays the agent's: without agentTabId the agent would
    // drive it as an unowned page, and it would not be kept alive when the user
    // leaves the thread.
    const agentTab = tabs.filter(t => t.origin === 'agent' && !t.pinned).pop();
    return agentTab ? { tabs, activeTabId: active.id, agentTabId: agentTab.id } : { tabs, activeTabId: active.id };
}

export interface DockSessionStore {
    save(threadId: string, session: Omit<DockSession, 'savedAt'>): void;
    remove(threadId: string): void;
    /** The record for a thread not yet touched in this process; marks it touched. */
    takeForResume(threadId: string): DockSession | null;
    /** Whether this process already saved or restored the thread's dock. */
    isTouched(threadId: string): boolean;
}

export function createDockSessionStore(storage: Storage): DockSessionStore {
    const touched = new Set<string>();
    return {
        save(threadId, session) {
            touched.add(threadId);
            const store = readStore(storage);
            store[threadId] = { ...session, savedAt: Date.now() };
            writeStore(storage, capSessions(store));
        },
        remove(threadId) {
            touched.add(threadId);
            const store = readStore(storage);
            if (!(threadId in store)) return;
            delete store[threadId];
            writeStore(storage, store);
        },
        takeForResume(threadId) {
            if (touched.has(threadId)) return null;
            touched.add(threadId);
            const record = readStore(storage)[threadId];
            return record && typeof record.workspaceId === 'string' ? record : null;
        },
        isTouched(threadId) {
            return touched.has(threadId);
        },
    };
}

let defaultStore: DockSessionStore | null = null;
/** The process-wide store over window.localStorage. */
export function getDockSessionStore(): DockSessionStore {
    if (!defaultStore) defaultStore = createDockSessionStore(window.localStorage);
    return defaultStore;
}
