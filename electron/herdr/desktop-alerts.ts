/**
 * Herdr agents that need the user, shown on this Mac: a toast that opens the
 * agent's tab, and the count on the Dock icon. The renderer sees every
 * computer's agents (this one's and the remembered ones'), so it decides
 * what happened; this puts it on screen once, however many windows report it.
 */
import { app, BrowserWindow, type WebContents } from 'electron';
import { bringMainWindowForward, getMainWindow } from '../main-window-ref';
import { getNotificationsManager, hasNotificationsManager } from '../notifications-manager';

export interface HerdrDesktopAlert {
    /** One change of one pane: windows that saw the same change send the same key. */
    key: string;
    title: string;
    /** Where the agent is: its space and computer. */
    subtitle?: string;
    body: string;
    /** What happened, when the body is the agent's own words. */
    status?: { label: string; tone?: 'attention' | 'done' };
    /** The agent's icon, as a data URL. */
    icon?: string;
    cta: string;
    /** The route that shows the agent. */
    path: string;
}

// Every window sees a change within moments of the others.
const SHOWN_FOR_MS = 5_000;
const shown = new Map<string, number>();

export function showHerdrAlert(alert: HerdrDesktopAlert): void {
    const now = Date.now();
    for (const [key, at] of shown) if (now - at > SHOWN_FOR_MS) shown.delete(key);
    if (shown.has(alert.key) || !hasNotificationsManager()) return;
    // The user is looking at that agent already.
    const focused = BrowserWindow.getFocusedWindow()?.webContents.getURL();
    if (focused && new URL(focused).hash === `#${alert.path}`) return;
    shown.set(alert.key, now);
    getNotificationsManager().notify({
        title: alert.title,
        subtitle: alert.subtitle || undefined,
        status: alert.status,
        message: alert.body,
        iconDataUrl: alert.icon?.startsWith('data:image/') ? alert.icon : undefined,
        cta: alert.cta,
        onClick: () => {
            const win = getMainWindow();
            if (!win) return;
            bringMainWindowForward(win);
            win.webContents.send('navigate-to-path', alert.path);
        },
    });
}

/** The main window's count of agents waiting on the user. */
export function setHerdrBadge(sender: WebContents, count: number): void {
    if (sender !== getMainWindow()?.webContents) return;
    app.setBadgeCount(Math.max(0, Math.floor(count) || 0));
}
