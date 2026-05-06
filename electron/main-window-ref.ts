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
import type { BrowserWindow } from 'electron';

let mainWindow: BrowserWindow | null = null;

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
    if (win.isMinimized()) win.restore();
    win.show();
    win.focus();
    win.webContents.send('navigate-to-thread', threadId);
    return true;
}
