/**
 * macOS-native notifications implementation — phase 1.
 *
 * Mirrors Yansu's `toast_window_darwin.go` end-to-end: NSWindow subclass with
 * `canBecomeKeyWindow → NO`, `NSStatusWindowLevel`, and the four collection
 * behaviors including `Transient | IgnoresCycle` (the two flags Electron
 * doesn't expose, and the reason a BrowserWindow-based toast hides Alma's
 * dock icon when shown in the background).
 *
 * Phase 1 supports: title + message + cta + icon, single visible toast,
 * click → onClick → auto-dismiss, auto-dismiss timer. Stacking, hover-pause,
 * action buttons, swipe-to-dismiss, theme bridge, and chime arrive in
 * subsequent phases.
 */
import { screen } from 'electron';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import { randomUUID } from 'node:crypto';
import { AlmaNotification } from '../src/types/notification';
import { diagLog } from './notifications-diag';

// The main process is bundled as ESM; bare `require` is unavailable. Build
// our own via createRequire so externalized native modules resolve from
// the project's node_modules at runtime.
const cjsRequire = createRequire(import.meta.url);

interface ResolvedNotification extends AlmaNotification {
    id: string;
    onClick?: () => void;
    onAction?: (actionId: string) => void;
    onDismiss?: () => void;
}

const PANEL_WIDTH = 400;
const PANEL_HEIGHT = 104;
const PANEL_TOP_MARGIN = 12;
const PANEL_RIGHT_MARGIN = 16;
const DEFAULT_AUTO_DISMISS_MS = 5_000;
const FADE_OUT_MS = 170;

interface NativeAddon {
    prewarm(): void;
    getActivationPolicy(): 'regular' | 'accessory' | 'prohibited' | 'unknown';
    show(opts: { id: string; html: string; x: number; y: number; width: number; height: number }): void;
    reveal(id: string): void;
    setBounds(id: string, opts: { x: number; y: number; width: number; height: number }): void;
    beginDismiss(id: string): void;
    close(id: string): void;
    setEventCallback(fn: ((id: string, type: string) => void) | null): void;
    toastTemplatePath: string;
}

let nativeAddon: NativeAddon | null = null;

/**
 * Lazy-load the addon. Throws on non-darwin or if the binary is missing —
 * callers that bind themselves to the native impl must already be gated on
 * `process.platform === 'darwin'` and graceful when the load fails.
 */
function loadNative(): NativeAddon {
    if (nativeAddon) return nativeAddon;
    if (process.platform !== 'darwin') {
        throw new Error('NativeNotificationsMac is macOS-only');
    }
    const mod = cjsRequire('alma-notifications') as NativeAddon;
    nativeAddon = mod;
    return mod;
}

export class NativeNotificationsMac {
    private active: ResolvedNotification | null = null;
    private queue: ResolvedNotification[] = [];
    private dismissTimer: ReturnType<typeof setTimeout> | null = null;
    private template: string;

    constructor() {
        const native = loadNative();
        this.template = fs.readFileSync(native.toastTemplatePath, 'utf8');
        native.setEventCallback((id, type) => this.handleNativeEvent(id, type));
        // Warm WebKit so the first toast paints quickly. Cheap, idempotent
        // (Yansu does the same).
        native.prewarm();
    }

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
        this.pump();
        return id;
    }

    clearAll(): void {
        const dismissed = [this.active, ...this.queue].filter((n): n is ResolvedNotification => Boolean(n));
        this.queue = [];
        this.cancelDismissTimer();
        if (this.active) {
            const id = this.active.id;
            this.active = null;
            this.beginDismissAndClose(id);
        }
        for (const n of dismissed) {
            try {
                n.onDismiss?.();
            } catch (err) {
                console.error('[notifications:native] onDismiss handler threw', err);
            }
        }
    }

    private pump(): void {
        if (this.active) return;
        const next = this.queue.shift();
        if (!next) return;
        this.active = next;
        this.present(next);
    }

    private present(n: ResolvedNotification): void {
        const native = loadNative();
        const html = this.renderHtml(n);
        const { x, y } = this.computePosition(PANEL_WIDTH, PANEL_HEIGHT);
        native.show({
            id: n.id,
            html,
            x,
            y,
            width: PANEL_WIDTH,
            height: PANEL_HEIGHT,
        });
        // Diagnostic policy sampling — only when ALMA_TOAST_DIAG_FILE is
        // set. Captures activation-policy state at multiple intervals to
        // catch any future regressions where AppKit demotes Alma when a
        // toast appears.
        if (process.env.ALMA_TOAST_DIAG_FILE) {
            diagLog('[native] show()', { id: n.id, x, y, policyBefore: native.getActivationPolicy() });
            setTimeout(() => diagLog('[native] policy +50ms', native.getActivationPolicy()), 50);
            setTimeout(() => diagLog('[native] policy +250ms', native.getActivationPolicy()), 250);
            setTimeout(() => diagLog('[native] policy +500ms', native.getActivationPolicy()), 500);
            setTimeout(() => diagLog('[native] policy +1000ms', native.getActivationPolicy()), 1000);
            setTimeout(() => diagLog('[native] policy +2000ms', native.getActivationPolicy()), 2000);
        }
        // Reveal happens on the 'ready' event from the WebView. Auto-dismiss
        // timer also starts then so the user actually sees the full
        // dismissMs duration.
    }

    private renderHtml(n: ResolvedNotification): string {
        const payload: Record<string, string> = {
            title: n.title,
            message: n.message,
        };
        if (n.cta) payload.cta = n.cta;
        if (n.iconDataUrl) payload.icon = n.iconDataUrl;
        const encoded = JSON.stringify(payload);
        return this.template.replace('/*__TOAST_DATA__*/ null', encoded);
    }

    private computePosition(width: number, height: number): { x: number; y: number } {
        const cursor = screen.getCursorScreenPoint();
        const display = screen.getDisplayNearestPoint(cursor);
        // Cocoa's coordinate system is bottom-up. Electron's `screen` API
        // gives us top-down coordinates; we have to flip Y to AppKit space.
        // The native side expects AppKit-space (origin = bottom-left of the
        // primary display, y grows upward).
        const primary = screen.getPrimaryDisplay();
        const xElectron = display.workArea.x + display.workArea.width - width - PANEL_RIGHT_MARGIN;
        const yElectronTop = display.workArea.y + PANEL_TOP_MARGIN;
        // Flip Y: AppKit y = totalHeight - electronY - windowHeight,
        // where totalHeight is the primary display's height (the origin
        // of AppKit's global coordinate space).
        const yAppKit = primary.bounds.height - yElectronTop - height;
        return { x: Math.round(xElectron), y: Math.round(yAppKit) };
    }

    private handleNativeEvent(id: string, type: string): void {
        if (process.env.ALMA_TOAST_DIAG_FILE) {
            diagLog('[native] event from WKWebView:', { id, type });
        }
        // Only act on the active notification's events. Stale ids (from a
        // toast we've already torn down) are ignored.
        switch (type) {
            case 'ready':
                this.handleReady(id);
                break;
            case 'click':
                this.handleClick(id);
                break;
            case 'close':
                // Phase 1: native side never emits 'close' on its own, so
                // this is a no-op. Phase 3 hover-pause/resume will use it.
                break;
            case 'pause':
            case 'resume':
                // Phase 3 — hover pause/resume of the auto-dismiss timer.
                break;
            default:
                console.warn('[notifications:native] unknown event', { id, type });
        }
    }

    private handleReady(id: string): void {
        if (!this.active || this.active.id !== id) return;
        const native = loadNative();
        native.reveal(id);
        const dismissMs = resolveAutoDismissMs(this.active.autoDismissMs);
        if (dismissMs !== null) {
            this.dismissTimer = setTimeout(() => this.handleAutoDismiss(id), dismissMs);
        }
    }

    private handleClick(id: string): void {
        if (!this.active || this.active.id !== id) return;
        const target = this.active;
        try {
            target.onClick?.();
        } catch (err) {
            console.error('[notifications:native] onClick handler threw', err);
        }
        this.finishActive(id, /* fromClick */ true);
    }

    private handleAutoDismiss(id: string): void {
        if (!this.active || this.active.id !== id) return;
        this.finishActive(id, /* fromClick */ false);
    }

    private finishActive(id: string, fromClick: boolean): void {
        if (!this.active || this.active.id !== id) return;
        const finished = this.active;
        this.active = null;
        this.cancelDismissTimer();
        // Only fire onDismiss when the toast is closing without the click
        // having already triggered onClick — matches the BrowserWindow
        // implementation's behavior of "click consumes dismiss".
        if (!fromClick) {
            try {
                finished.onDismiss?.();
            } catch (err) {
                console.error('[notifications:native] onDismiss handler threw', err);
            }
        }
        this.beginDismissAndClose(id);
        // Pump next from queue after the fade has begun — the next toast's
        // window will be created in parallel, which feels snappier than
        // serializing on the previous one's full close.
        setTimeout(() => this.pump(), FADE_OUT_MS);
    }

    private beginDismissAndClose(id: string): void {
        const native = loadNative();
        native.beginDismiss(id);
        setTimeout(() => {
            try {
                native.close(id);
            } catch (err) {
                console.error('[notifications:native] close failed', err);
            }
        }, FADE_OUT_MS);
    }

    private cancelDismissTimer(): void {
        if (this.dismissTimer) {
            clearTimeout(this.dismissTimer);
            this.dismissTimer = null;
        }
    }
}

/**
 * Returns ms-until-auto-dismiss, or null when the caller has opted out
 * (`autoDismissMs === false`) — meaning the toast should stay until the
 * user dismisses it explicitly.
 */
function resolveAutoDismissMs(value: number | false | undefined): number | null {
    if (value === false) return null;
    if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) {
        return DEFAULT_AUTO_DISMISS_MS;
    }
    return value;
}

/**
 * Probe whether the native implementation is available (built + loadable).
 * Used by the manager to decide between native and BrowserWindow paths
 * without crashing the main process if the binary is missing.
 */
export function isNativeNotificationsAvailable(): boolean {
    if (process.platform !== 'darwin') return false;
    try {
        loadNative();
        return true;
    } catch (err) {
        diagLog('[native] addon unavailable, falling back to BrowserWindow:', String((err && (err as Error).stack) || err));
        return false;
    }
}
