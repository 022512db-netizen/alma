/**
 * Floating notification manager — the Alma analogue of Littlebird's
 * lb-notifications panel. Owns a single panel BrowserWindow that is:
 *
 *   - Lazily created when the first notification is queued
 *   - Positioned at the top-right of the display closest to the cursor
 *   - `type: 'panel'` + `focusable: false` on macOS so clicks don't activate Alma
 *   - Click-through by default (`setIgnoreMouseEvents(true, { forward: true })`),
 *     toggled off by the renderer on hover so the dismiss / action buttons
 *     remain interactive without the panel ever swallowing background clicks
 *   - Destroyed once the queue empties so we're not paying for an idle window
 */
import { app, BrowserWindow, ipcMain, screen } from 'electron';
import path from 'node:path';
import { randomUUID } from 'node:crypto';
import { AlmaNotification, AlmaNotificationChannels } from '../src/types/notification';

interface ResolvedNotification extends AlmaNotification {
    id: string;
    onClick?: () => void;
    onAction?: (actionId: string) => void;
    onDismiss?: () => void;
}

/**
 * Snapshot of the active Alma theme. Pushed by any window that hosts a
 * ThemeProvider (main, settings, etc) whenever effectiveTheme / base46
 * vars / font tokens change. The notifications panel is a standalone
 * BrowserWindow with its own `<html>`, so it can't inherit the class +
 * CSS-variable mutations the main window applies — we mirror them here.
 */
interface NotificationThemeSnapshot {
    mode: 'light' | 'dark';
    cssVars?: Record<string, string>;
    fontFamily?: string;
    fontSize?: number;
}

const PANEL_WIDTH = 400;
const PANEL_HEIGHT = 320;
const PANEL_TOP_MARGIN = 12;
const PANEL_RIGHT_MARGIN = 16;

class NotificationsManager {
    private panel: BrowserWindow | null = null;
    private creating: Promise<BrowserWindow | null> | null = null;
    private active: ResolvedNotification | null = null;
    private queue: ResolvedNotification[] = [];
    private rendererReady = false;
    private idleDestroyTimer: ReturnType<typeof setTimeout> | null = null;
    private rendererDist: string;
    private viteDevServerUrl: string | undefined;
    private preloadPath: string;
    /**
     * Latest theme snapshot pushed by any Alma window. Cached so a
     * just-spawned panel can sync immediately on `did-finish-load` instead
     * of starting in default theme and flashing into the user's choice.
     */
    private themeSnapshot: NotificationThemeSnapshot | null = null;

    constructor(opts: { rendererDist: string; viteDevServerUrl: string | undefined; preloadPath: string }) {
        this.rendererDist = opts.rendererDist;
        this.viteDevServerUrl = opts.viteDevServerUrl;
        this.preloadPath = opts.preloadPath;
        this.registerIpc();
    }

    /**
     * Public: queue a notification. Returns the assigned id so callers can
     * track / dismiss programmatically later.
     */
    notify(
        input: Omit<AlmaNotification, 'id'> & {
            id?: string;
            onClick?: () => void;
            onAction?: (actionId: string) => void;
            onDismiss?: () => void;
        }
    ): string {
        const id = input.id ?? randomUUID();
        const resolved: ResolvedNotification = {
            id,
            title: input.title,
            message: input.message,
            cta: input.cta,
            actions: input.actions,
            autoDismissMs: input.autoDismissMs,
            iconDataUrl: input.iconDataUrl,
            onClick: input.onClick,
            onAction: input.onAction,
            onDismiss: input.onDismiss,
        };
        this.queue.push(resolved);
        this.cancelIdleDestroy();
        void this.pump();
        return id;
    }

    /** Public: drop everything in flight and tear down the panel. */
    clearAll(): void {
        const dismissed = [this.active, ...this.queue].filter((n): n is ResolvedNotification => Boolean(n));
        this.queue = [];
        this.active = null;
        for (const n of dismissed) {
            try {
                n.onDismiss?.();
            } catch (err) {
                console.error('[notifications] onDismiss handler threw', err);
            }
        }
        this.broadcastQueueCount();
        this.scheduleIdleDestroy();
    }

    private async pump(): Promise<void> {
        if (this.active) return;
        const next = this.queue.shift();
        if (!next) {
            this.scheduleIdleDestroy();
            return;
        }
        this.active = next;
        const panel = await this.ensurePanel();
        if (!panel || panel.isDestroyed()) return;
        this.broadcastQueueCount();
        const send = () => {
            if (!panel.isDestroyed()) {
                panel.webContents.send(AlmaNotificationChannels.Show, this.toRendererPayload(next));
            }
        };
        if (this.rendererReady) {
            send();
        } else {
            // First mount: wait for the renderer to come up.
            panel.webContents.once('did-finish-load', send);
        }
    }

    private toRendererPayload(n: ResolvedNotification): AlmaNotification {
        return {
            id: n.id,
            title: n.title,
            message: n.message,
            cta: n.cta,
            actions: n.actions,
            autoDismissMs: n.autoDismissMs,
            iconDataUrl: n.iconDataUrl,
        };
    }

    private async ensurePanel(): Promise<BrowserWindow | null> {
        if (this.panel && !this.panel.isDestroyed()) {
            this.repositionPanelOnCursorDisplay(this.panel);
            return this.panel;
        }
        if (this.creating) return this.creating;
        this.creating = this.createPanel().finally(() => {
            this.creating = null;
        });
        return this.creating;
    }

    private async createPanel(): Promise<BrowserWindow | null> {
        await app.whenReady();
        const isMac = process.platform === 'darwin';

        const panel = new BrowserWindow({
            width: PANEL_WIDTH,
            height: PANEL_HEIGHT,
            show: false,
            frame: false,
            resizable: false,
            movable: false,
            minimizable: false,
            maximizable: false,
            fullscreenable: false,
            closable: false,
            skipTaskbar: true,
            transparent: true,
            backgroundColor: '#00000000',
            hasShadow: false,
            roundedCorners: false,
            // NOTE: do NOT set `alwaysOnTop: true` in the constructor on
            // macOS panels — it interacts badly with NSApp activation
            // policy and causes the Alma dock icon (and main window) to
            // disappear. We elevate via `setAlwaysOnTop` below instead,
            // mirroring the moreMenu fix in electron/main.ts:1847.
            // `focusable: false` is the Electron-side stand-in for macOS
            // NSWindowStyleMaskNonactivatingPanel — without it, clicking the
            // dismiss button would activate Alma and steal focus from the
            // user's current app.
            focusable: false,
            type: isMac ? 'panel' : undefined,
            webPreferences: {
                preload: this.preloadPath,
                nodeIntegration: false,
                contextIsolation: true,
                devTools: !app.isPackaged,
                // Allow Web Audio to play immediately. The notification panel
                // is created programmatically (no user gesture in this window),
                // so without this Chromium would suspend AudioContext and our
                // chime would only fire after the first hover/click.
                autoplayPolicy: 'no-user-gesture-required',
                additionalArguments: ['--alma-window-role=notifications'],
            },
        });

        if (isMac) {
            panel.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true });
            // `pop-up-menu` instead of `screen-saver` — the latter sits at
            // kCGScreenSaverWindowLevel and, combined with `type: 'panel'` +
            // `focusable: false`, causes macOS to re-evaluate NSApp's
            // activation policy when the panel is order-fronted while Alma
            // is in the background, yanking the dock icon. Same failure
            // mode and same fix as moreMenu (electron/main.ts:1847).
            panel.setAlwaysOnTop(true, 'pop-up-menu');
            // Even at pop-up-menu level the combo `focusable: false` +
            // `type: 'panel'` + `setVisibleOnAllWorkspaces(true)` is enough
            // to flip NSApp into accessory mode and hide the dock icon —
            // empirically verified: without this call, the icon stays gone;
            // with it, the icon reappears as the panel mounts. moreMenu
            // doesn't need this guard because it uses `focusable: true` and
            // never marks itself cross-space.
            if (app.dock) void app.dock.show().catch(() => {});
        } else {
            panel.setAlwaysOnTop(true);
        }
        panel.setIgnoreMouseEvents(true, { forward: true });

        this.repositionPanelOnCursorDisplay(panel);

        if (this.viteDevServerUrl) {
            panel.loadURL(this.viteDevServerUrl + '/notifications.html');
        } else {
            panel.loadFile(path.join(this.rendererDist, 'notifications.html'));
        }

        panel.once('ready-to-show', () => {
            if (!panel.isDestroyed()) panel.showInactive();
        });

        panel.webContents.once('did-finish-load', () => {
            this.rendererReady = true;
            this.broadcastQueueCount();
            // Push the cached theme so the panel paints in the user's
            // colors on its very first frame (no light→dark flash).
            if (this.themeSnapshot && !panel.isDestroyed()) {
                panel.webContents.send('alma-notification:theme', this.themeSnapshot);
            }
        });

        panel.on('closed', () => {
            this.panel = null;
            this.rendererReady = false;
        });

        // Re-arm click-through whenever the panel loses key — mirrors the
        // ResignKey observer in Littlebird's window-event addon. On Alma the
        // panel is `focusable: false` so this is belt + suspenders, but it
        // matters when devtools or another floater briefly steal focus.
        panel.on('blur', () => {
            if (!panel.isDestroyed()) panel.setIgnoreMouseEvents(true, { forward: true });
        });

        // Multi-display safety: if displays change mid-flight, re-pin the
        // panel to the cursor's current screen.
        const handleDisplayChange = () => {
            if (panel.isDestroyed()) return;
            this.repositionPanelOnCursorDisplay(panel);
        };
        screen.on('display-added', handleDisplayChange);
        screen.on('display-removed', handleDisplayChange);
        screen.on('display-metrics-changed', handleDisplayChange);
        panel.on('closed', () => {
            screen.off('display-added', handleDisplayChange);
            screen.off('display-removed', handleDisplayChange);
            screen.off('display-metrics-changed', handleDisplayChange);
        });

        this.panel = panel;
        return panel;
    }

    /** Top-right of the display nearest the current cursor position. */
    private repositionPanelOnCursorDisplay(panel: BrowserWindow): void {
        const cursor = screen.getCursorScreenPoint();
        const display = screen.getDisplayNearestPoint(cursor);
        const [w] = panel.getSize();
        const x = display.workArea.x + Math.max(0, display.workArea.width - w - PANEL_RIGHT_MARGIN);
        const y = display.workArea.y + PANEL_TOP_MARGIN;
        panel.setPosition(Math.round(x), Math.round(y));
    }

    private broadcastQueueCount(): void {
        if (!this.panel || this.panel.isDestroyed()) return;
        this.panel.webContents.send(AlmaNotificationChannels.QueueChanged, this.queue.length);
    }

    private scheduleIdleDestroy(): void {
        this.cancelIdleDestroy();
        // Small delay so back-to-back notifications don't churn the window.
        this.idleDestroyTimer = setTimeout(() => {
            if (this.active || this.queue.length > 0) return;
            if (this.panel && !this.panel.isDestroyed()) {
                this.panel.destroy();
            }
            this.panel = null;
            this.rendererReady = false;
        }, 1500);
    }

    private cancelIdleDestroy(): void {
        if (this.idleDestroyTimer) {
            clearTimeout(this.idleDestroyTimer);
            this.idleDestroyTimer = null;
        }
    }

    /**
     * Cache + forward a theme snapshot. Called via IPC from any Alma window
     * whose ThemeProvider has just (re)applied colors. We cache so newly
     * spawned panels can sync on first paint, AND forward live so an
     * already-open panel updates immediately when the user toggles dark
     * mode in Settings.
     */
    setTheme(snapshot: NotificationThemeSnapshot): void {
        this.themeSnapshot = snapshot;
        if (this.panel && !this.panel.isDestroyed()) {
            this.panel.webContents.send('alma-notification:theme', snapshot);
        }
    }

    private registerIpc(): void {
        // ── Public surface (exposed to ALL renderers via preload) ──────────
        ipcMain.handle('alma-notification:public-notify', (_evt, input: AlmaNotification) => {
            if (!input || typeof input.title !== 'string' || typeof input.message !== 'string') {
                throw new Error('alma-notification:public-notify requires { title, message }');
            }
            return this.notify(input);
        });
        ipcMain.handle('alma-notification:public-clear-all', () => {
            this.clearAll();
        });
        ipcMain.handle('alma-notification:public-test', () => {
            return this.notify({
                title: 'Hello from Alma',
                message: 'This is a Littlebird-style floating notification. Hover to pause auto-dismiss; swipe right or click ✕ to clear.',
                cta: 'Click for more',
                actions: [
                    { id: 'ok', label: 'OK' },
                    { id: 'dismiss', label: 'Dismiss', variant: 'destructive' },
                ],
            });
        });

        // Theme bridge — any Alma window's ThemeProvider calls `set` after it
        // applies colors so the notification panel can mirror them on its
        // own document. `get` lets the panel renderer pull the cached
        // snapshot eagerly on mount, before the next push arrives.
        ipcMain.handle('alma-notification:set-theme', (_evt, snapshot: NotificationThemeSnapshot) => {
            if (snapshot && (snapshot.mode === 'light' || snapshot.mode === 'dark')) {
                this.setTheme(snapshot);
            }
        });
        ipcMain.handle('alma-notification:get-theme', () => this.themeSnapshot);

        // ── Internal channels (talk to the notifications panel renderer) ──
        // Renderer signals "I'm done, give me the next one (or destroy me)".
        ipcMain.on(AlmaNotificationChannels.Dismiss, () => {
            const finished = this.active;
            this.active = null;
            if (finished) {
                try {
                    finished.onDismiss?.();
                } catch (err) {
                    console.error('[notifications] onDismiss handler threw', err);
                }
            }
            void this.pump();
        });

        ipcMain.on(AlmaNotificationChannels.ClearAll, () => {
            this.clearAll();
        });

        ipcMain.on(AlmaNotificationChannels.Click, (_evt, payload: { id: string }) => {
            const target = this.active?.id === payload?.id ? this.active : null;
            if (!target) return;
            try {
                target.onClick?.();
            } catch (err) {
                console.error('[notifications] onClick handler threw', err);
            }
        });

        ipcMain.on(AlmaNotificationChannels.Action, (_evt, payload: { id: string; actionId: string }) => {
            const target = this.active?.id === payload?.id ? this.active : null;
            if (!target) return;
            try {
                target.onAction?.(payload.actionId);
            } catch (err) {
                console.error('[notifications] onAction handler threw', err);
            }
        });

        // Renderer toggles click-through on hover-enter / hover-leave so the
        // panel only ever intercepts the mouse when the cursor is directly
        // over the visible card.
        ipcMain.on(AlmaNotificationChannels.SetClickThrough, (_evt, enabled: boolean) => {
            if (!this.panel || this.panel.isDestroyed()) return;
            this.panel.setIgnoreMouseEvents(!!enabled, { forward: true });
        });

        // Renderer signals "fully animated in" — mirrors Littlebird's
        // `presented` event. Currently a no-op but kept on the wire so we
        // can plug in analytics / sound here later without changing the
        // protocol.
        ipcMain.on(AlmaNotificationChannels.Presented, () => {
            /* no-op for now */
        });
    }
}

let instance: NotificationsManager | null = null;

export function initNotificationsManager(opts: { rendererDist: string; viteDevServerUrl: string | undefined; preloadPath: string }): NotificationsManager {
    if (!instance) instance = new NotificationsManager(opts);
    return instance;
}

export function getNotificationsManager(): NotificationsManager {
    if (!instance) throw new Error('NotificationsManager not initialized — call initNotificationsManager() first');
    return instance;
}
