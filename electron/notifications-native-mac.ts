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

// The main process is bundled as ESM; bare `require` is unavailable. Build
// our own via createRequire so externalized native modules resolve from
// the project's node_modules at runtime.
const cjsRequire = createRequire(import.meta.url);

interface ResolvedNotification extends AlmaNotification {
    id: string;
    onClick?: () => void;
    onAction?: (actionId: string) => void;
    onDismiss?: () => void;
    /** Fires after the entrance animation completes (presented at 100% alpha). */
    onPresented?: () => void;
}

interface VisibleToast {
    notification: ResolvedNotification;
    /** 0-based stack index from the top. Mutated as siblings close above. */
    index: number;
    /** The card's height, as the page measured its content ('height:' event). */
    cardHeight: number;
    /** Timer that fires `handleAutoDismiss`. Null when not armed (yet/ever). */
    dismissTimer: ReturnType<typeof setTimeout> | null;
    /** Set after the WKWebView posts 'ready' and we've called reveal. */
    ready: boolean;
    /**
     * Hover-pause bookkeeping. `timerArmedAt` is the wall-clock ms at which
     * `dismissTimer` was last started (initial reveal OR a `resume` event);
     * `timerRemainingMs` is the budget that timer was given. On `pause` we
     * cancel the timer and store `timerRemainingMs - (now - timerArmedAt)`
     * so `resume` can re-arm with the leftover.
     */
    timerArmedAt: number | null;
    timerRemainingMs: number | null;
}

/**
 * Window dimensions are LARGER than the visible card so:
 *
 *   - the heavy macOS-style shadow (`0 12px 32px -4px`) has room
 *   - the entrance `translateY(-18px)` doesn't push the card past
 *     the window's top edge
 *   - the exit `translateX(440px)` slides the card into a wide
 *     transparent right-side region of the window WITHOUT the
 *     NSWindow mask clipping the card's right shadow mid-animation
 *
 * Card visual position inside the window: top=36px, left=28px, width=360px,
 * height that of its content (at most kCardMaxHeight, 128, in addon.mm). The window extends ~212px right of the card to
 * give the slide-right exit room; that extra strip is fully transparent
 * and extends past the screen's right edge, so the card slides off-screen
 * cleanly without any visible "shadow cut at window edge" artefact.
 */
const PANEL_WIDTH = 600;
const PANEL_HEIGHT = 180;
/** Visual top of the first card relative to display.workArea.y. */
const VISUAL_TOP_MARGIN = 12;
/** Where inside the window the visible card sits (matches absolute `top` / `left` on `.card` in toast.html). */
const CARD_OFFSET_TOP = 36;
const CARD_OFFSET_LEFT = 28;
const CARD_VISIBLE_WIDTH = 360;
const PANEL_RIGHT_MARGIN = 16;
/** Space between stacked cards, as in macOS Notification Center. */
const STACK_GAP = 12;
/** A card's height until its page has measured it (kCardHeight in addon.mm). */
const DEFAULT_CARD_HEIGHT = 110;
const MAX_VISIBLE = 5;
const DEFAULT_AUTO_DISMISS_MS = 5_000;
/**
 * Native side animates window frame.origin.x slide + alphaValue → 0 over
 * 250ms during dismiss; we wait this long before calling `close` so the
 * animation completes (or the slot reaches alpha=0 invisible state)
 * before the slot is reused or torn down.
 */
const FADE_OUT_MS = 250;

interface NativeAddon {
    prewarm(): void;
    show(opts: { id: string; html: string; x: number; y: number; width: number; height: number }): void;
    reveal(id: string): void;
    setBounds(id: string, opts: { x: number; y: number; width: number; height: number }): void;
    beginDismiss(id: string): void;
    close(id: string): void;
    setAppearance(id: string, mode: 'light' | 'dark'): void;
    /** Run arbitrary JS in the toast's WKWebView. Used by the theme bridge to push CSS variable updates. */
    evaluate(id: string, code: string): void;
    setEventCallback(fn: ((id: string, type: string) => void) | null): void;
    /** Translate window.frame.x by `dx` from the rest position (live drag tracking). */
    swipeUpdate(id: string, dx: number): void;
    /** Spring window back to its rest origin after a non-committing swipe. */
    swipeCancel(id: string): void;
    /** Update the toast's `data-queue-count` so its Clear All hover button can render conditionally. */
    setQueueCount(id: string, count: number): void;
    toastTemplatePath: string;
    /** Base64 data URL for the bundled Alma icon, embedded into toasts that don't supply their own. */
    defaultIconDataUrl: string;
}

export interface ToastThemeSnapshot {
    mode: 'light' | 'dark';
    /**
     * Resolved CSS custom properties from Alma's ThemeProvider — `--foreground`,
     * `--primary`, `--muted-foreground`, etc. The toast template consumes
     * these for text colors so toasts honor whatever theme (including
     * custom base16 palettes) the user has active, not just light/dark.
     */
    cssVars?: Record<string, string>;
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
    /**
     * Mtime (ms) of the template file as of the last read. We re-`stat`
     * on every render and re-read when mtime advances, so iterating on
     * `toast.html` during dev hot-reloads the next notification —
     * no Electron restart needed. The cost is one `stat()` syscall per
     * `notify()` call (sub-millisecond), which is well below the
     * threshold worth gating behind a dev-mode flag.
     */
    private templateMtimeMs = 0;
    /** Latest theme pushed by Alma's ThemeProvider. Defaults to light until set. */
    private themeMode: 'light' | 'dark' = 'light';
    /** Latest CSS variable snapshot from Alma's ThemeProvider (--foreground, --primary, etc). */
    private themeCssVars: Record<string, string> = {};

    constructor() {
        const native = loadNative();
        // Initial template read — populates `this.template` so the
        // first notification doesn't pay the read cost in `getTemplate`.
        // Subsequent calls re-read only when the file's mtime advances.
        this.template = '';
        this.template = this.getTemplate();
        native.setEventCallback((id, type) => this.handleNativeEvent(id, type));
        // Warm WebKit so the first toast paints quickly. Cheap, idempotent.
        native.prewarm();
    }

    /**
     * Return the (possibly hot-reloaded) toast HTML template with the
     * default Alma icon data URL already baked in. Cheap-stat-then-read:
     * a single `fs.statSync` runs per call, but the file is only
     * re-read + re-baked when its mtime has advanced past the last
     * cached value. So edits to `toast.html` while Alma is running
     * propagate to the very next `notify()` — no Electron restart.
     */
    private getTemplate(): string {
        const native = loadNative();
        try {
            const stat = fs.statSync(native.toastTemplatePath);
            if (stat.mtimeMs !== this.templateMtimeMs) {
                const raw = fs.readFileSync(native.toastTemplatePath, 'utf8');
                this.template = raw.replace('/*__ALMA_ICON_DATA_URL__*/', native.defaultIconDataUrl || '');
                this.templateMtimeMs = stat.mtimeMs;
            }
        } catch (err) {
            // Stat / read failed (file moved, perms, etc) — fall back
            // to whatever's currently cached. Better to render a slightly
            // stale toast than to crash the main process or render an
            // empty card.
            console.error('[notifications:native] template re-read failed', err);
        }
        return this.template;
    }

    notify(
        input: Omit<AlmaNotification, 'id'> & {
            id?: string;
            onClick?: () => void;
            onAction?: (actionId: string) => void;
            onDismiss?: () => void;
            onPresented?: () => void;
        }
    ): string {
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
        this.pending.push(resolved);
        this.drain();
        return id;
    }

    /**
     * Apply Alma's effective theme to every visible toast and cache it so
     * future toasts render in the right mode + colors from the first
     * frame. Called via NotificationsManager from the renderer's
     * ThemeProvider whenever effectiveTheme / base16 vars change.
     */
    setTheme(snapshot: ToastThemeSnapshot): void {
        this.themeMode = snapshot.mode === 'dark' ? 'dark' : 'light';
        this.themeCssVars = snapshot.cssVars ?? {};
        // For toasts not yet shown, the new theme is baked into the
        // template at render time. Live (already-visible) toasts need an
        // `evaluate` round-trip to update their CSS vars in place — by
        // the time a toast is on screen its WKWebView has finished its
        // initial parse, so the timing race that affected post-show
        // evaluate calls doesn't apply here.
        const native = loadNative();
        const cssVarsScript = buildCssVarsScript(this.themeCssVars);
        for (const v of this.visible) {
            native.setAppearance(v.notification.id, this.themeMode);
            if (cssVarsScript) {
                native.evaluate(v.notification.id, cssVarsScript);
            }
        }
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
                cardHeight: DEFAULT_CARD_HEIGHT,
                dismissTimer: null,
                ready: false,
                timerArmedAt: null,
                timerRemainingMs: null,
            };
            this.visible.push(toast);
            this.present(toast);
        }
        this.broadcastQueueCount();
    }

    /**
     * Push the current pending-queue length into every visible toast so
     * its Clear All hover pill can render conditionally. Must be called
     * any time `pending.length` could have changed.
     */
    private broadcastQueueCount(): void {
        const native = loadNative();
        const count = this.pending.length;
        for (const v of this.visible) {
            try {
                native.setQueueCount(v.notification.id, count);
            } catch (err) {
                console.error('[notifications:native] setQueueCount failed', err);
            }
        }
    }

    private present(toast: VisibleToast): void {
        const native = loadNative();
        const html = this.renderHtml(toast.notification);
        const { x, y } = this.computePosition(this.stackOffset(toast.index));
        native.show({
            id: toast.notification.id,
            html,
            x,
            y,
            width: PANEL_WIDTH,
            height: PANEL_HEIGHT,
        });
        // Apply current theme's NSVisualEffectView material immediately. The
        // CSS `data-theme` attribute and the resolved `--foreground` /
        // `--primary` etc. tokens are already baked into the rendered HTML
        // via the template substitutions in `renderHtml`, so the toast
        // paints with correct colors from the first frame — no
        // post-show `evaluateJavaScript` round-trip (which raced the
        // WKWebView's page parse and silently dropped vars).
        native.setAppearance(toast.notification.id, this.themeMode);
    }

    private renderHtml(n: ResolvedNotification): string {
        const payload: Record<string, unknown> = {
            title: n.title,
            message: n.message,
        };
        if (n.subtitle) payload.subtitle = n.subtitle;
        if (n.status) payload.status = { label: n.status.label, tone: n.status.tone ?? '' };
        if (n.cta) payload.cta = n.cta;
        if (n.iconDataUrl) payload.icon = n.iconDataUrl;
        // Pass through the resolved auto-dismiss budget so the in-page
        // progress bar and the TS dismiss timer animate over the same
        // duration. `null` (= sticky toast) is encoded as 0 — the JS side
        // hides the bar when it sees a non-positive duration.
        const dismissMs = resolveAutoDismissMs(n.autoDismissMs);
        payload.autoDismissMs = dismissMs ?? 0;
        // Action buttons: { id, label, variant? }. The HTML renderer only
        // draws this row when actions[] is non-empty; otherwise the
        // single-string `cta` slot stays. The action id is encoded in
        // the event-channel `type` string as `action:<id>` because the
        // bridge only carries 2 strings (toastId, type) — see
        // `handleNativeEvent`.
        if (n.actions && n.actions.length > 0) {
            payload.actions = n.actions.map(a => ({
                id: a.id,
                label: a.label,
                variant: a.variant === 'destructive' ? 'destructive' : 'default',
            }));
        }
        const encoded = JSON.stringify(payload);
        const cssVarsBlock = buildCssVarsBlock(this.themeCssVars);
        // Use `getTemplate()` (not the raw field) so edits to
        // `toast.html` hot-reload into the next notification without
        // an Electron restart — see the method's docstring for the
        // mtime-based re-read protocol.
        return this.getTemplate()
            .replace('/*__TOAST_DATA__*/ null', encoded)
            .replace("/*__ALMA_THEME__*/'light'", `/*__ALMA_THEME__*/'${this.themeMode}'`)
            .replace('/*__ALMA_THEME_VARS__*/', cssVarsBlock);
    }

    /** How far below the first card's top the card at `index` sits. */
    private stackOffset(index: number): number {
        let offset = 0;
        for (const t of this.visible) if (t.index < index) offset += t.cardHeight + STACK_GAP;
        return offset;
    }

    /**
     * Stacked top-right of the cursor's display, AppKit coordinate space
     * (origin = bottom-left of the primary display, y grows upward).
     *
     * The visible card's right edge should land at
     * `display.workArea.right - PANEL_RIGHT_MARGIN`. The card sits at
     * `CARD_OFFSET_LEFT` inside the window, so the window's left edge =
     * card-right-screen − (CARD_OFFSET_LEFT + CARD_VISIBLE_WIDTH).
     * The remainder of the window (PANEL_WIDTH − that anchor) extends
     * RIGHT of the visible card, off the screen edge, providing the
     * transparent slide-out runway for the exit animation.
     */
    private computePosition(offset: number): { x: number; y: number } {
        const cursor = screen.getCursorScreenPoint();
        const display = screen.getDisplayNearestPoint(cursor);
        const primary = screen.getPrimaryDisplay();
        const cardRightScreen = display.workArea.x + display.workArea.width - PANEL_RIGHT_MARGIN;
        const xElectron = cardRightScreen - (CARD_OFFSET_LEFT + CARD_VISIBLE_WIDTH);
        const yVisibleTop = display.workArea.y + VISUAL_TOP_MARGIN + offset;
        const yElectronTop = yVisibleTop - CARD_OFFSET_TOP;
        // Flip Y: AppKit y = totalHeight - electronY - windowHeight.
        const yAppKit = primary.bounds.height - yElectronTop - PANEL_HEIGHT;
        return { x: Math.round(xElectron), y: Math.round(yAppKit) };
    }

    private handleNativeEvent(id: string, type: string): void {
        // Compound events with a payload encode the payload after a
        // colon: `action:<id>` for action button click, `swipe:<dx>`
        // for live drag updates. Keeps us from having to widen the
        // addon's N-API callback shape (which is just two strings).
        if (type.startsWith('action:')) {
            this.handleAction(id, type.slice('action:'.length));
            return;
        }
        if (type.startsWith('height:')) {
            const toast = this.findVisible(id);
            const h = parseFloat(type.slice('height:'.length));
            if (toast && Number.isFinite(h) && h > 0 && h !== toast.cardHeight) {
                toast.cardHeight = h;
                this.repackVisible();
            }
            return;
        }
        if (type.startsWith('swipe:')) {
            const dx = parseFloat(type.slice('swipe:'.length));
            if (Number.isFinite(dx)) loadNative().swipeUpdate(id, dx);
            return;
        }
        switch (type) {
            case 'ready':
                this.handleReady(id);
                break;
            case 'presented': {
                // Entrance animation completed (window at 100% alpha).
                // Fire the caller's onPresented hook — used for
                // analytics or anything that wants to gate on actual
                // visibility (vs. mere queueing).
                const t = this.findVisible(id);
                if (t?.notification.onPresented) {
                    try {
                        t.notification.onPresented();
                    } catch (err) {
                        console.error('[notifications:native] onPresented handler threw', err);
                    }
                }
                break;
            }
            case 'click':
                this.handleClick(id);
                break;
            case 'close':
                break;
            case 'pause':
                this.handlePause(id);
                break;
            case 'resume':
                this.handleResume(id);
                break;
            case 'dismiss':
                // Hover ✕ button click — same lifecycle as auto-dismiss
                // (fires onDismiss, NOT onClick).
                this.handleAutoDismiss(id);
                break;
            case 'swipe-cancel':
                // Drag released without crossing the threshold — animate
                // the window back to its rest origin.
                loadNative().swipeCancel(id);
                // Resume the auto-dismiss timer, since the drag had
                // paused it.
                this.handleResume(id);
                break;
            case 'swipe-dismiss':
                // Drag released past threshold — same lifecycle as a
                // hover ✕ click.
                this.handleAutoDismiss(id);
                break;
            case 'clear-all':
                // Clear All hover button: dismiss every visible AND
                // pending notification.
                this.clearAll();
                break;
            default:
                console.warn('[notifications:native] unknown event', { id, type });
        }
    }

    /**
     * Action button click: fire onAction(id), then close the toast (same
     * lifecycle as a body click — the user has resolved this notification).
     * onDismiss does NOT fire on action clicks, matching the BrowserWindow
     * path semantics.
     */
    private handleAction(toastId: string, actionId: string): void {
        const toast = this.findVisible(toastId);
        if (!toast) return;
        try {
            toast.notification.onAction?.(actionId);
        } catch (err) {
            console.error('[notifications:native] onAction handler threw', err);
        }
        // `fromClick=true` → onDismiss is suppressed, matching the
        // "click consumes dismiss" rule we apply to body clicks.
        this.finishToast(toastId, /* fromClick */ true);
    }

    private handleReady(id: string): void {
        const toast = this.findVisible(id);
        if (!toast || toast.ready) return;
        const native = loadNative();
        native.reveal(id);
        toast.ready = true;
        const dismissMs = resolveAutoDismissMs(toast.notification.autoDismissMs);
        if (dismissMs !== null) {
            this.armDismissTimer(toast, dismissMs);
        }
    }

    /**
     * Hover entered the card: freeze the dismiss timer at its current
     * remaining budget. The CSS progress bar pauses itself locally via
     * `animation-play-state: paused` so the user gets immediate visual
     * feedback even before this round-trip lands.
     */
    private handlePause(id: string): void {
        const toast = this.findVisible(id);
        if (!toast) return;
        if (toast.dismissTimer === null || toast.timerArmedAt === null || toast.timerRemainingMs === null) {
            return;
        }
        const elapsed = Date.now() - toast.timerArmedAt;
        const remaining = Math.max(0, toast.timerRemainingMs - elapsed);
        clearTimeout(toast.dismissTimer);
        toast.dismissTimer = null;
        toast.timerArmedAt = null;
        toast.timerRemainingMs = remaining;
    }

    /** Hover left the card: re-arm dismiss with whatever budget is left. */
    private handleResume(id: string): void {
        const toast = this.findVisible(id);
        if (!toast) return;
        if (toast.timerRemainingMs === null) return;
        // Already running, or already fired and we're mid-cleanup.
        if (toast.dismissTimer !== null) return;
        if (toast.timerRemainingMs <= 0) {
            this.handleAutoDismiss(id);
            return;
        }
        this.armDismissTimer(toast, toast.timerRemainingMs);
    }

    private armDismissTimer(toast: VisibleToast, ms: number): void {
        toast.timerArmedAt = Date.now();
        toast.timerRemainingMs = ms;
        toast.dismissTimer = setTimeout(() => this.handleAutoDismiss(toast.notification.id), ms);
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
            const { x, y } = this.computePosition(this.stackOffset(toast.index));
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
        toast.timerArmedAt = null;
        toast.timerRemainingMs = null;
    }

    private findVisible(id: string): VisibleToast | null {
        return this.visible.find(v => v.notification.id === id) ?? null;
    }
}

/**
 * Build a CSS rule body — `:root { --foo: bar; --baz: qux; }` — that's
 * safe to splice into a `<style>` block at HTML render time. Used to
 * bake Alma's theme tokens into the initial style cascade so we don't
 * need a runtime `evaluateJavaScript` to mutate
 * `documentElement.style` (which races the WKWebView's page parse and
 * silently applies to the wrong document).
 *
 * Keys are validated against `^--[\w-]+$`; values strip `<`, `}`, and
 * `*\/` so a malformed token can't break out of the rule body or
 * smuggle in a `</style>` close.
 */
function buildCssVarsBlock(cssVars: Record<string, string>): string {
    const entries = Object.entries(cssVars)
        .filter(([k, v]) => /^--[\w-]+$/.test(k) && typeof v === 'string')
        .map(([k, v]) => [k, v.replace(/[<}]|\*\//g, '')] as const);
    if (entries.length === 0) return '';
    return `:root{${entries.map(([k, v]) => `${k}:${v};`).join('')}}`;
}

/**
 * Build a JS snippet that applies a map of CSS custom properties to the
 * toast's document root via `style.setProperty`. Used by `setTheme` for
 * LIVE updates to already-visible toasts; new toasts get the values
 * baked in via `buildCssVarsBlock` at render time instead.
 *
 * Returns an empty string when the map is empty, so callers can
 * `if (script) native.evaluate(id, script)` without a pointless
 * round-trip. Keys/values are JSON-encoded to safely escape any quotes
 * in oklch() / rgb() values that Alma's tokens may contain.
 */
function buildCssVarsScript(cssVars: Record<string, string>): string {
    const entries = Object.entries(cssVars).filter(([k, v]) => k && v);
    if (entries.length === 0) return '';
    const lines = entries.map(([k, v]) => `s.setProperty(${JSON.stringify(k)}, ${JSON.stringify(v)});`).join('');
    return `(function(){var s=document.documentElement.style;${lines}})();`;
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
        console.warn('[notifications:native] addon unavailable, falling back to BrowserWindow', err);
        return false;
    }
}
