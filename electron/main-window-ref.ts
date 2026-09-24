/**
 * Tiny shared registry for the main BrowserWindow.
 *
 * Background: main.ts holds the `win` reference for the primary chat window,
 * but other modules in the main process (server.ts, notifications-manager.ts)
 * also need to focus / navigate that specific window. Heuristics like
 * `BrowserWindow.getAllWindows().find(w => w.getTitle() === 'Alma')` aren't
 * safe because every window that loads `index.html` inherits the same title,
 * including the QuickChat panel — so the wrong window kept getting focused.
 *
 * Keeping this in its own file (rather than re-exporting from main.ts)
 * avoids circular imports: server.ts is constructed FROM main.ts, so it
 * can't import from main.ts directly.
 */
import { app, type BrowserWindow } from 'electron';

let mainWindow: BrowserWindow | null = null;
let settingsOpener: ((tab?: string) => unknown) | null = null;

export function setMainWindow(w: BrowserWindow | null): void {
    mainWindow = w;
}

export function getMainWindow(): BrowserWindow | null {
    if (!mainWindow) return null;
    if (mainWindow.isDestroyed()) return null;
    return mainWindow;
}

/**
 * Focus the main window and ask the renderer to navigate to a thread.
 * Restores from minimized, brings forward, and shows if hidden — i.e. the
 * "click a notification" experience.
 */
export function focusMainWindowAndNavigateToThread(threadId: string): boolean {
    const win = getMainWindow();
    if (!win) return false;
    bringMainWindowForward(win);
    win.webContents.send('navigate-to-thread', threadId);
    return true;
}

/** Restore, show and focus the main window — except in a hidden dev instance (ALMA_START_HIDDEN=1), which never puts a window on screen. */
export function bringMainWindowForward(win: BrowserWindow): void {
    if (!app.isPackaged && process.env.ALMA_START_HIDDEN === '1') return;
    if (win.isMinimized()) win.restore();
    win.show();
    win.focus();
}

/** main.ts registers its Settings window opener here, so server-side code (e.g. a notification's click) can open a Settings tab. */
export function setSettingsOpener(opener: ((tab?: string) => unknown) | null): void {
    settingsOpener = opener;
}

/** Open Settings at `tab` (`tab#anchor` is understood too). False when no opener is registered (headless). */
export function openSettingsTab(tab?: string): boolean {
    if (!settingsOpener) return false;
    void settingsOpener(tab);
    return true;
}
