/**
 * The sidebar browser's tab strip, mirrored for the phone.
 *
 * The renderer owns the tabs (src/atoms/browserTabs.ts) and publishes each
 * workspace's list here (iab:tabs); a phone's live-browser socket
 * (iab-live.ts) shows that strip, follows the active tab, and sends tab
 * commands back, which main forwards to the renderer (iab:tab-command) so
 * the desktop's own tab store stays the single source of truth.
 *
 * A phone watching a tab that is not the agent-bound one needs frames from
 * that tab's guest, so it binds the guest under a per-tab "viewer" key
 * (`<workspaceId>#tab:<tabId>`), ref-counted here across sockets.
 */

import { getMainWindow } from './main-window-ref';
import { iabManager, viewerKey } from './tools/iabManager';

export interface IabTabSnapshotTab {
    id: string;
    url: string;
    title: string;
    loading: boolean;
    pinned: boolean;
    /** The agent's own tab (the one `alma iab` drives). */
    agent: boolean;
    /** The tab's guest WebContents, once its <webview> is ready. */
    webContentsId: number | null;
}

export interface IabTabSnapshot {
    tabs: IabTabSnapshotTab[];
    activeTabId: string;
}

export type IabTabCommand =
    | { action: 'view'; id: string }
    | { action: 'close'; id: string }
    | { action: 'new'; url?: string }
    | { action: 'navigate'; id: string; url: string };

const snapshots = new Map<string, IabTabSnapshot>();
const listeners = new Set<(workspaceId: string) => void>();
const viewerRefs = new Map<string, number>();

function isSnapshot(v: unknown): v is IabTabSnapshot {
    if (!v || typeof v !== 'object') return false;
    const s = v as Partial<IabTabSnapshot>;
    return Array.isArray(s.tabs) && typeof s.activeTabId === 'string';
}

/** Renderer → main: this workspace's tab strip (null when its browser unmounts). */
export function setIabTabs(workspaceId: string, snapshot: unknown): void {
    if (!workspaceId) return;
    if (snapshot === null || snapshot === undefined) {
        if (!snapshots.delete(workspaceId)) return;
    } else {
        if (!isSnapshot(snapshot)) return;
        snapshots.set(workspaceId, {
            activeTabId: snapshot.activeTabId,
            tabs: snapshot.tabs
                .filter(t => t && typeof t.id === 'string')
                .map(t => ({
                    id: t.id,
                    url: typeof t.url === 'string' ? t.url : '',
                    title: typeof t.title === 'string' ? t.title : '',
                    loading: !!t.loading,
                    pinned: !!t.pinned,
                    agent: !!t.agent,
                    webContentsId: typeof t.webContentsId === 'number' ? t.webContentsId : null,
                })),
        });
    }
    for (const cb of [...listeners]) {
        try {
            cb(workspaceId);
        } catch {
            // one viewer must not break the others
        }
    }
}

export function getIabTabs(workspaceId: string): IabTabSnapshot | undefined {
    return snapshots.get(workspaceId);
}

export function onIabTabsChanged(cb: (workspaceId: string) => void): () => void {
    listeners.add(cb);
    return () => {
        listeners.delete(cb);
    };
}

/** Main → renderer: a phone asked for a tab change; the renderer's tab store applies it. */
export function sendIabTabCommand(workspaceId: string, command: IabTabCommand): boolean {
    const win = getMainWindow();
    if (!win || win.isDestroyed()) return false;
    win.webContents.send('iab:tab-command', { workspaceId, ...command });
    return true;
}

/**
 * Bind a tab's guest under its viewer key for one more socket. Returns the
 * key to drive it through, or undefined when the guest is gone.
 */
export function acquireViewer(workspaceId: string, tabId: string, webContentsId: number): string | undefined {
    const key = viewerKey(workspaceId, tabId);
    const bound = iabManager.toolWebContents(key);
    if (!bound || bound.id !== webContentsId) {
        const r = iabManager.bindGuest(key, webContentsId, { userOwned: true });
        if (!r.success) return undefined;
    }
    viewerRefs.set(key, (viewerRefs.get(key) ?? 0) + 1);
    return key;
}

export function releaseViewer(key: string): void {
    const n = (viewerRefs.get(key) ?? 0) - 1;
    if (n > 0) {
        viewerRefs.set(key, n);
        return;
    }
    viewerRefs.delete(key);
    iabManager.unbindGuest(key);
}
