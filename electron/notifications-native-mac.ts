/**
 * macOS-native notifications implementation.
 *
 * Mirrors Yansu's `wails-gui/toast_window_darwin.go` end-to-end: each toast
 * is its own `NSWindow` subclass (`canBecomeKeyWindow → NO`,
 * `NSStatusWindowLevel`, `Transient | IgnoresCycle`) hosting a `WKWebView`,
 * created and torn down via the `alma-notifications` native addon. The two
 * collection-behavior flags Electron does not expose are what keep AppKit
 * from re-evaluating the activation policy when toasts appear in the
 * background, so Alma's dock icon stays visible.
 *
 * Phase 1 — single visible toast, click → onClick → auto-dismiss.
 * Phase 2 (this rev) — multi-toast stacking + pending queue, ported from
 *   Yansu's visible[]/pending[] model. Up to MAX_VISIBLE simultaneous
 *   toasts; overflow waits in `pending` and promotes as slots free up.
 *   Each visible toast carries its own auto-dismiss timer; close triggers
 *   re-packing (animated frame change) of the remaining stack.
 *
 * Subsequent phases will add hover-pause/resume, action buttons,
 * swipe-to-dismiss, theme bridge, and the chime.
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

interface VisibleToast {
    notification: ResolvedNotification;
    /** 0-based stack index from the top. Mutated as siblings close above. */
    index: number;
    /** Timer that fires `handleAutoDismiss`. Null when not armed (yet/ever). */
    dismissTimer: ReturnType<typeof setTimeout> | null;
    /** Set after the WKWebView posts 'ready' and we've called reveal. */
    ready: boolean;
}

const PANEL_WIDTH = 400;
const PANEL_HEIGHT = 104;
const PANEL_TOP_MARGIN = 12;
const PANEL_RIGHT_MARGIN = 16;
/**
 * Negative gap so each card overlaps its predecessor by 6px in window space,
 * cancelling 6 of the 8px top margin baked into the toast HTML and leaving
 * a tight ~2px visual gap between stacked cards. Matches Yansu's setup.
 */
const STACK_GAP = -6;
const MAX_VISIBLE = 5;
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
    private visible: VisibleToast[] = [];
    private pending: ResolvedNotification[] = [];
    private template: string;

    constructor() {
        const native = loadNative();
        this.template = fs.readFileSync(native.toastTemplatePath, 'utf8');
        native.setEventCallback((id, type) => this.handleNativeEvent(id, type));
        // Warm WebKit so the first toast paints quickly. Cheap, idempotent.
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
        this.pending.push(resolved);
        this.drain();
        return id;
    }

    clearAll(): void {
        // Snapshot everything first so we fire onDismiss exactly once per
        // notification, regardless of whether it was visible or pending.
        const dismissed = [...this.visible.map(v => v.notification), ...this.pending];
        this.pending = [];
        const visibleSnapshot = [...this.visible];
        this.visible = [];
        for (const v of visibleSnapshot) {
            this.cancelTimer(v);
            this.beginCloseAnimation(v.notification.id);
        }
        for (const n of dismissed) {
            try {
                n.onDismiss?.();
            } catch (err) {
                console.error('[notifications:native] onDismiss handler threw', err);
            }
        }
    }

    /**
     * Promote pending items into visible while there's room. Called after
     * `notify()`, after a toast finishes, and after `clearAll()`. Idempotent.
     */
    private drain(): void {
        while (this.visible.length < MAX_VISIBLE && this.pending.length > 0) {
            const next = this.pending.shift();
            if (!next) break;
            const toast: VisibleToast = {
                notification: next,
                index: this.visible.length,
                dismissTimer: null,
                ready: false,
            };
            this.visible.push(toast);
            this.present(toast);
        }
    }

    private present(toast: VisibleToast): void {
        const native = loadNative();
        const html = this.renderHtml(toast.notification);
        const { x, y } = this.computePosition(toast.index);
        native.show({
            id: toast.notification.id,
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
            diagLog('[native] show()', { id: toast.notification.id, index: toast.index, x, y, policyBefore: native.getActivationPolicy() });
            setTimeout(() => diagLog('[native] policy +50ms', native.getActivationPolicy()), 50);
            setTimeout(() => diagLog('[native] policy +250ms', native.getActivationPolicy()), 250);
            setTimeout(() => diagLog('[native] policy +500ms', native.getActivationPolicy()), 500);
            setTimeout(() => diagLog('[native] policy +1000ms', native.getActivationPolicy()), 1000);
            setTimeout(() => diagLog('[native] policy +2000ms', native.getActivationPolicy()), 2000);
        }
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

    /**
     * Stacked top-right of the cursor's display, AppKit coordinate space
     * (origin = bottom-left of the primary display, y grows upward).
     */
    private computePosition(index: number): { x: number; y: number } {
        const cursor = screen.getCursorScreenPoint();
        const display = screen.getDisplayNearestPoint(cursor);
        const primary = screen.getPrimaryDisplay();
        const xElectron = display.workArea.x + display.workArea.width - PANEL_WIDTH - PANEL_RIGHT_MARGIN;
        const yElectronTop = display.workArea.y + PANEL_TOP_MARGIN + (PANEL_HEIGHT + STACK_GAP) * index;
        // Flip Y: AppKit y = totalHeight - electronY - windowHeight.
        const yAppKit = primary.bounds.height - yElectronTop - PANEL_HEIGHT;
        return { x: Math.round(xElectron), y: Math.round(yAppKit) };
    }

    private handleNativeEvent(id: string, type: string): void {
        if (process.env.ALMA_TOAST_DIAG_FILE) {
            diagLog('[native] event from WKWebView:', { id, type });
        }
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
        const toast = this.findVisible(id);
        if (!toast || toast.ready) return;
        const native = loadNative();
        native.reveal(id);
        toast.ready = true;
        const dismissMs = resolveAutoDismissMs(toast.notification.autoDismissMs);
        if (dismissMs !== null) {
            toast.dismissTimer = setTimeout(() => this.handleAutoDismiss(id), dismissMs);
        }
    }

    private handleClick(id: string): void {
        const toast = this.findVisible(id);
        if (!toast) return;
        try {
            toast.notification.onClick?.();
        } catch (err) {
            console.error('[notifications:native] onClick handler threw', err);
        }
        this.finishToast(id, /* fromClick */ true);
    }

    private handleAutoDismiss(id: string): void {
        const toast = this.findVisible(id);
        if (!toast) return;
        this.finishToast(id, /* fromClick */ false);
    }

    /**
     * Tear down a single visible toast: stop its timer, fire onDismiss
     * (only if not consumed by the click), animate it out, remove from
     * `visible`, repack the remaining cards, and pull from `pending`.
     */
    private finishToast(id: string, fromClick: boolean): void {
        const idx = this.visible.findIndex(v => v.notification.id === id);
        if (idx === -1) return;
        const toast = this.visible[idx];
        this.cancelTimer(toast);
        // "Click consumes dismiss": matches the BrowserWindow path semantics
        // so consumers register either onClick or onDismiss without having
        // to dedup.
        if (!fromClick) {
            try {
                toast.notification.onDismiss?.();
            } catch (err) {
                console.error('[notifications:native] onDismiss handler threw', err);
            }
        }
        this.visible.splice(idx, 1);
        for (let i = 0; i < this.visible.length; i++) {
            this.visible[i].index = i;
        }
        this.beginCloseAnimation(id);
        this.repackVisible();
        // Drain pending only after the fade has begun — gives a moment
        // before the next card pops in to fill the slot, feels less abrupt.
        setTimeout(() => this.drain(), FADE_OUT_MS);
    }

    /**
     * Animate every still-visible toast to its (possibly new) stack
     * position. No-op for the toast that's currently fading out — the
     * native side's beginDismiss + close handle it.
     */
    private repackVisible(): void {
        const native = loadNative();
        for (const toast of this.visible) {
            const { x, y } = this.computePosition(toast.index);
            native.setBounds(toast.notification.id, { x, y, width: PANEL_WIDTH, height: PANEL_HEIGHT });
        }
    }

    private beginCloseAnimation(id: string): void {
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

    private cancelTimer(toast: VisibleToast): void {
        if (toast.dismissTimer) {
            clearTimeout(toast.dismissTimer);
            toast.dismissTimer = null;
        }
    }

    private findVisible(id: string): VisibleToast | null {
        return this.visible.find(v => v.notification.id === id) ?? null;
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
