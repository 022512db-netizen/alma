/**
 * Floating notification manager.
 *
 * Two implementations live behind this orchestrator:
 *
 * 1. **Native NSPanel path** (default everywhere on macOS): delegates
 *    to `NativeNotificationsMac`, which mirrors Yansu's
 *    `wails-gui/toast_window_darwin.go` end-to-end — `NSPanel` subclass
 *    with `nonactivatingPanel` style, `canBecomeKeyWindow → NO`,
 *    `Transient | IgnoresCycle` collection behavior, WKWebView. No
 *    Electron BrowserWindow involved. AppKit never re-evaluates the
 *    activation policy, so the dock icon stays visible when a toast
 *    appears in the background, and clicks on the toast don't pull
 *    Alma to the foreground.
 *
 * 2. **BrowserWindow fallback** (safety net): a `type: 'panel'`
 *    BrowserWindow with `focusable: false`, made cross-Space with
 *    `skipTransformProcessType` so Alma's activation policy is never
 *    touched (the old `app.dock.show()` counter-toggle left ghost Dock
 *    tiles behind). Used when:
 *      - Windows (the addon target is `none` there; Linux hands
 *        notifications to the system daemon, see notifications-linux.ts)
 *      - the addon failed to load (binary missing / ABI mismatch)
 *      - `ALMA_NATIVE_NOTIFICATIONS=0` explicitly set as an escape hatch
 *
 * Renderer-side rendering happens inside `notifications.html`. Click-through
 * is on by default (`setIgnoreMouseEvents(true, { forward: true })`) and
 * toggled off by the renderer on hover so dismiss / action buttons remain
 * interactive without the panel ever swallowing background clicks.
 */
import { app, BrowserWindow, globalShortcut, ipcMain, nativeTheme, screen } from 'electron';
import path from 'node:path';
import { randomUUID } from 'node:crypto';
import { AlmaNotification, AlmaNotificationChannels } from '../src/types/notification';
import { NativeNotificationsMac, isNativeNotificationsAvailable } from './notifications-native-mac';
import { LinuxSystemNotifications, shouldUseLinuxSystemNotifications } from './notifications-linux';

/**
 * Feature flag for the native NSWindow + WKWebView notifications path.
 * Native is the only first-class implementation now — the BrowserWindow
 * fallback exists only as a safety net for non-darwin builds and for
 * the rare case where the addon binary fails to load (corrupt
 * download, ABI mismatch, etc.).
 *
 *   - `ALMA_NATIVE_NOTIFICATIONS=0` → force the BrowserWindow fallback
 *     (escape hatch if the native path regresses in production)
 *   - any other value → use the native path when the addon is available
 *
 * On Windows / Linux the addon target is `none` (binding.gyp), so
 * `isNativeNotificationsAvailable()` returns false there and the
 * fallback kicks in regardless of this flag.
 */
function shouldUseNativePath(): boolean {
    return process.env.ALMA_NATIVE_NOTIFICATIONS !== '0';
}

interface ResolvedNotification extends AlmaNotification {
    id: string;
    onClick?: () => void;
    onAction?: (actionId: string) => void;
    onDismiss?: () => void;
    /** Fires after the entrance animation completes. Native path only — the BrowserWindow fallback never wires this. */
    onPresented?: () => void;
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
    /**
     * The user's raw theme *intent* ('system' | 'light' | 'dark'), as opposed
     * to the resolved `mode`. Used to drive `nativeTheme.themeSource`: when the
     * user picks 'system' we must hand 'system' back to the OS rather than
     * pinning it to the resolved mode — pinning would shadow
     * `prefers-color-scheme` and break later live OS-appearance switches.
     */
    themeSource?: 'system' | 'light' | 'dark';
    cssVars?: Record<string, string>;
    fontFamily?: string;
    fontSize?: number;
}

const PANEL_WIDTH = 400;
const PANEL_HEIGHT = 320;
const PANEL_TOP_MARGIN = 12;
const PANEL_RIGHT_MARGIN = 16;
/**
 * `setIgnoreMouseEvents(true, { forward: true })` is implemented on Windows
 * with a system-wide low-level mouse hook (WH_MOUSE_LL): every cursor move
 * on the machine round-trips through Alma's main process, which makes the
 * whole desktop's cursor stutter while a toast is up. On Windows we ignore
 * mouse events WITHOUT forwarding and instead poll the cursor against the
 * card's rect, re-enabling hit-testing only when it is over the card.
 */
const FORWARD_MOUSE_EVENTS = process.platform !== 'win32';
const CURSOR_POLL_MS = 50;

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
     * If set, notify/clearAll are forwarded to the native NSWindow + WKWebView
     * implementation instead of using the BrowserWindow panel path. Set when
     * `shouldUseNativePath()` returns true AND the addon loaded successfully.
     */
    private nativeImpl: NativeNotificationsMac | null = null;
    /** Linux: the desktop's own notification daemon (freedesktop D-Bus). */
    private linuxImpl: LinuxSystemNotifications | null = null;
    /**
     * Latest theme snapshot pushed by any Alma window. Cached so a
     * just-spawned panel can sync immediately on `did-finish-load` instead
     * of starting in default theme and flashing into the user's choice.
     */
    private themeSnapshot: NotificationThemeSnapshot | null = null;

    /** Card rect in panel (DIP) coordinates, reported by the renderer. */
    private cardRect: { x: number; y: number; width: number; height: number } | null = null;
    private cursorPollTimer: ReturnType<typeof setInterval> | null = null;

    /** Set on before-quit; no panel may be (re)created while the app quits. */
    private quitting = false;

    constructor(opts: { rendererDist: string; viteDevServerUrl: string | undefined; preloadPath: string }) {
        this.rendererDist = opts.rendererDist;
        this.viteDevServerUrl = opts.viteDevServerUrl;
        this.preloadPath = opts.preloadPath;
        if (shouldUseNativePath() && isNativeNotificationsAvailable()) {
            try {
                this.nativeImpl = new NativeNotificationsMac();
                console.log(
                    `[notifications] using native NSPanel path (default; ALMA_NATIVE_NOTIFICATIONS=${process.env.ALMA_NATIVE_NOTIFICATIONS ?? 'unset'})`
                );
            } catch (err) {
                console.warn('[notifications] native init failed, falling back to BrowserWindow', err);
                this.nativeImpl = null;
            }
        }
        if (shouldUseLinuxSystemNotifications() && LinuxSystemNotifications.isAvailable()) {
            this.linuxImpl = new LinuxSystemNotifications();
            console.log('[notifications] using the system notification daemon (Linux)');
        }
        this.registerIpc();
        this.registerDevShortcut();
        // The fallback panel is `closable: false`, and on macOS a window that
        // cannot be closed cancels app.quit() — so a toast that was up (or
        // queued) at Cmd+Q / restart time kept Alma alive and blocked macOS
        // shutdown (Discord: Alex). Tear it down before windows are closed.
        app.on('before-quit', () => {
            this.quitting = true;
            this.cancelIdleDestroy();
            if (this.panel && !this.panel.isDestroyed()) {
                this.panel.destroy();
            }
            this.panel = null;
            this.rendererReady = false;
        });
    }

    /**
     * Dev-only global shortcut for firing a sample toast — saves the
     * round-trip of "send a real message → send Alma to background →
     * wait for the AI to reply" while iterating on the toast UI.
     *
     * Default accelerator: `Cmd/Ctrl + Shift + T`. Override with
     * `ALMA_DEV_NOTIFY_SHORTCUT` (e.g. `Cmd+Alt+0`). Set
     * `ALMA_DEV_NOTIFY_SHORTCUT=off` to disable. Press multiple
     * times in rapid succession to exercise stacking.
     *
     * Only registered in unpackaged builds — never ships to prod.
     */
    private registerDevShortcut(): void {
        if (app.isPackaged) return;
        const override = process.env.ALMA_DEV_NOTIFY_SHORTCUT;
        if (override === 'off') return;
        const accel = override && override.length > 0 ? override : 'CommandOrControl+Shift+T';
        let counter = 0;
        const ok = globalShortcut.register(accel, () => {
            counter += 1;
            // Cycle test variants so dev runs exercise every render path:
            //   1, 4, 7, … → single CTA
            //   2, 5, 8, … → two action buttons
            //   3, 6, 9, … → action buttons with a destructive variant
            const variant = counter % 3;
            const base = {
                title: `Dev toast #${counter}`,
                message: 'Triggered by the dev shortcut. Press the same combo again to fire another and exercise stacking.',
                autoDismissMs: 8_000,
            };
            if (variant === 1) {
                this.notify({ ...base, cta: 'Open conversation' });
            } else if (variant === 2) {
                this.notify({
                    ...base,
                    actions: [
                        { id: 'reply', label: 'Reply' },
                        { id: 'view', label: 'View' },
                    ],
                    onAction: id => console.log('[dev toast] action', id),
                });
            } else {
                this.notify({
                    ...base,
                    actions: [
                        { id: 'discard', label: 'Discard', variant: 'destructive' },
                        { id: 'keep', label: 'Keep' },
                    ],
                    onAction: id => console.log('[dev toast] action', id),
                });
            }
        });
        if (ok) {
            console.log(`[notifications] dev shortcut registered: ${accel}`);
        } else {
            console.warn(`[notifications] could not register dev shortcut ${accel} (probably taken by another app)`);
        }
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
            onPresented?: () => void;
        }
    ): string {
        // A hidden dev instance (ALMA_START_HIDDEN=1) never puts a window on
        // screen, and the toast panel is one: log what would have shown instead.
        if (!app.isPackaged && process.env.ALMA_START_HIDDEN === '1') {
            const id = input.id ?? randomUUID();
            console.info('[Notifications] hidden dev instance, not shown:', JSON.stringify({ id, title: input.title, message: input.message, cta: input.cta }));
            return id;
        }
        if (this.nativeImpl) {
            return this.nativeImpl.notify(input);
        }
        if (this.linuxImpl) {
            return this.linuxImpl.notify(input);
        }
        const id = input.id ?? randomUUID();
        const resolved: ResolvedNotification = {
            id,
            title: input.title,
            subtitle: input.subtitle,
            status: input.status,
            message: input.message,
            cta: input.cta,
            actions: input.actions,
            autoDismissMs: input.autoDismissMs,
            iconDataUrl: input.iconDataUrl,
            onClick: input.onClick,
            onAction: input.onAction,
            onDismiss: input.onDismiss,
            onPresented: input.onPresented,
        };
        this.queue.push(resolved);
        this.cancelIdleDestroy();
        void this.pump();
        return id;
    }

    /** Public: drop everything in flight and tear down the panel. */
    clearAll(): void {
        if (this.nativeImpl) {
            this.nativeImpl.clearAll();
            return;
        }
        if (this.linuxImpl) {
            this.linuxImpl.clearAll();
            return;
        }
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
            subtitle: n.subtitle,
            status: n.status,
            message: n.message,
            cta: n.cta,
            actions: n.actions,
            autoDismissMs: n.autoDismissMs,
            iconDataUrl: n.iconDataUrl,
        };
    }

    private async ensurePanel(): Promise<BrowserWindow | null> {
        if (this.quitting) return null;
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
            // `focusable: false` is the Electron-side stand-in for macOS
            // NSWindowStyleMaskNonactivatingPanel — without it, clicking the
            // dismiss button would activate Alma and steal focus from the
            // user's current app.
            //
            // NOTE: this BrowserWindow path is the FALLBACK used when the
            // native NSWindow path (alma-notifications addon) is unavailable
            // or opted out via ALMA_NATIVE_NOTIFICATIONS=0. af72d06d blamed
            // the `type: 'panel'` + cross-Space + status-level combination
            // for flipping NSApp into accessory mode; the actual culprit was
            // `setVisibleOnAllWorkspaces(…, { visibleOnFullScreen: true })`,
            // which by default runs TransformProcessType(UIElement) on the
            // whole app — see pip/pipStack.ts. Phase 6 deletes this whole
            // path; the native impl matches Yansu's clean approach.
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
            // `skipTransformProcessType` keeps Alma a Foreground app, so the
            // Dock tile never blinks out and the old `app.dock.show()`
            // counter-toggle is gone — that UIElement→Foreground round trip
            // is exactly what leaves ghost Alma tiles in the Dock
            // (Electron #24407).
            panel.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true, skipTransformProcessType: true });
            // `pop-up-menu` rather than `screen-saver` — the screen-saver
            // level (kCGScreenSaverWindowLevel) interacts with the
            // panel + cross-Space combo to demote NSApp's activation
            // policy more aggressively. See af72d06d for the matching
            // moreMenu fix in electron/main.ts.
            panel.setAlwaysOnTop(true, 'pop-up-menu');
        } else {
            panel.setAlwaysOnTop(true);
        }
        this.setPanelClickThrough(panel, true);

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
            this.cardRect = null;
            this.stopCursorPoll();
        });

        // Re-arm click-through whenever the panel loses key — mirrors the
        // ResignKey observer in Littlebird's window-event addon. On Alma the
        // panel is `focusable: false` so this is belt + suspenders, but it
        // matters when devtools or another floater briefly steal focus.
        panel.on('blur', () => {
            if (!panel.isDestroyed()) this.setPanelClickThrough(panel, true);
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

        if (this.quitting) {
            panel.destroy();
            return null;
        }
        this.panel = panel;
        return panel;
    }

    private setPanelClickThrough(panel: BrowserWindow, enabled: boolean): void {
        if (FORWARD_MOUSE_EVENTS) {
            panel.setIgnoreMouseEvents(enabled, { forward: true });
            return;
        }
        panel.setIgnoreMouseEvents(enabled);
        if (enabled && this.cardRect) this.startCursorPoll(panel);
        else this.stopCursorPoll();
    }

    /** Windows only: stands in for `forward: true` — see FORWARD_MOUSE_EVENTS. */
    private startCursorPoll(panel: BrowserWindow): void {
        if (this.cursorPollTimer) return;
        this.cursorPollTimer = setInterval(() => {
            const rect = this.cardRect;
            if (panel.isDestroyed() || !rect) {
                this.stopCursorPoll();
                return;
            }
            const cursor = screen.getCursorScreenPoint();
            const bounds = panel.getContentBounds();
            const x = cursor.x - bounds.x;
            const y = cursor.y - bounds.y;
            if (x >= rect.x && x < rect.x + rect.width && y >= rect.y && y < rect.y + rect.height) {
                // Hand the mouse to the card; its mouseleave re-arms click-through.
                this.stopCursorPoll();
                panel.setIgnoreMouseEvents(false);
            }
        }, CURSOR_POLL_MS);
    }

    private stopCursorPoll(): void {
        if (this.cursorPollTimer) {
            clearInterval(this.cursorPollTimer);
            this.cursorPollTimer = null;
        }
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
        // Forward to native path too — NSVisualEffectView material follows
        // `mode`, and `cssVars` (--foreground, --primary, …) are pushed
        // into each toast's WKWebView so text colors honor Alma's active
        // theme rather than a hard-coded indigo.
        if (this.nativeImpl) {
            this.nativeImpl.setTheme({ mode: snapshot.mode, cssVars: snapshot.cssVars });
        }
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
                // Drive the whole app's native appearance from Alma's in-app
                // theme. Transparent windows (main, settings, share, …) sit on
                // an `electron-liquid-glass` NSVisualEffectView whose material
                // follows `NSApp.effectiveAppearance`. Without this, a user in
                // macOS Light mode running Alma's dark theme gets a LIGHT glass
                // material bleeding through `backdrop-blur` panels (e.g. the
                // settings sidebar) → washed-out / inverted colors that only a
                // repaint (toggling a setting) fixed. Forcing themeSource keeps
                // the native material in lockstep so the first paint is correct,
                // and existing NSVisualEffectViews re-render their material when
                // it changes. Guard against redundant churn. Prefer the raw
                // intent ('system' keeps the OS in control) and fall back to
                // the resolved mode for older renderers that don't send it.
                const desiredSource = snapshot.themeSource ?? snapshot.mode;
                if (nativeTheme.themeSource !== desiredSource) {
                    nativeTheme.themeSource = desiredSource;
                }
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
            this.setPanelClickThrough(this.panel, !!enabled);
        });

        ipcMain.on(AlmaNotificationChannels.SetCardRect, (_evt, rect: { x: number; y: number; width: number; height: number } | null) => {
            this.cardRect = rect && rect.width > 0 && rect.height > 0 ? rect : null;
            if (!this.cardRect) this.stopCursorPoll();
            else if (this.panel && !this.panel.isDestroyed() && this.panel.isVisible()) this.setPanelClickThrough(this.panel, true);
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

/**
 * Whether desktop notifications are available at all.
 *
 * The manager needs an Electron renderer (rendererDist, a preload script, a
 * window to show), so it is never initialized in headless mode -- and headless
 * is not a broken state, it is a supported way to run the server. Callers that
 * fire an OPTIONAL notification should check this instead of calling
 * `getNotificationsManager()` and catching the throw: the throw path logs a
 * scary "not initialized" line on a perfectly healthy run, once per background
 * reply (29 times in one benchmark run), burying the errors that do matter.
 */
export function hasNotificationsManager(): boolean {
    return instance !== null;
}
