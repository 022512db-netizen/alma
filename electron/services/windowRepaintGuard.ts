/**
 * Blank-frame recovery for the transparent macOS main window.
 *
 * The main window is `transparent: true` on macOS so the native Liquid Glass
 * layer can show through. The glass is an AppKit view and keeps drawing no
 * matter what Chromium does — so whenever the renderer's composited frame is
 * lost and not replaced, the user sees a frosted rectangle with nothing in
 * it (desktop wallpaper and other windows blurred through the glass). Two
 * reported paths get there: the machine wakes from sleep (the GPU process or
 * the window's compositor surface is torn down while the display is off),
 * and a renderer that stops producing frames after the surface was evicted.
 * Neither emits `render-process-gone`, so the existing crash recovery never
 * runs and the window stays see-through until the app is restarted.
 *
 * Two layers:
 *  1. Repaint on the events that are known to drop frames (power resume,
 *     screen unlock, GPU process gone): cheap, unconditional.
 *  2. A probe that reads back a few small patches of the window from the
 *     compositor and, when every sampled pixel is fully transparent although
 *     the window and the page both count as visible, climbs a recovery ladder:
 *     invalidate → bounds nudge → interface reload (only with a live renderer,
 *     bounded and rate-limited so a persistent failure cannot loop).
 *
 * Everything the app paints has a non-zero alpha (`bg-background` under the
 * whole layout, opaque onboarding curtains, the loading placeholder), so a
 * fully transparent patch at three places of the window is never a legitimate
 * frame; the second consecutive blank probe is what triggers action, so a
 * single in-between frame does not.
 */
import { app, powerMonitor, type BrowserWindow, type Rectangle } from 'electron';

export type ProbeOutcome = 'painted' | 'blank' | 'timeout' | 'skipped';
export type RecoveryAction = 'invalidate' | 'nudge' | 'reload' | 'report';

/** Side of the square patches read back from the compositor. */
export const PROBE_PATCH_SIZE = 16;
/** The window corners are rounded (26px) and transparent by design; stay clear of them. */
const CORNER_MARGIN = 40;

/**
 * True when no sampled pixel of the bitmap has any alpha. Works for both the
 * BGRA (macOS/Windows) and RGBA (Linux) layouts NativeImage#toBitmap returns —
 * alpha is the fourth byte of a pixel in both.
 */
export function isBlankBitmap(bitmap: Uint8Array, width: number, height: number): boolean {
    if (width <= 0 || height <= 0 || bitmap.length < width * height * 4) return true;
    // At most ~256 samples per patch keeps the scan constant-time whatever
    // the patch size or the display scale factor.
    const step = Math.max(1, Math.floor(Math.sqrt((width * height) / 256)));
    for (let y = 0; y < height; y += step) {
        for (let x = 0; x < width; x += step) {
            if (bitmap[(y * width + x) * 4 + 3] !== 0) return false;
        }
    }
    return true;
}

/** Three patches: under the title bar, dead centre, above the composer. */
export function probeRects(contentSize: { width: number; height: number }): Rectangle[] {
    const size = PROBE_PATCH_SIZE;
    const { width, height } = contentSize;
    if (width < CORNER_MARGIN * 2 + size || height < CORNER_MARGIN * 2 + size) return [];
    const cx = Math.floor(width / 2 - size / 2);
    return [
        { x: cx, y: CORNER_MARGIN, width: size, height: size },
        { x: cx, y: Math.floor(height / 2 - size / 2), width: size, height: size },
        { x: cx, y: height - CORNER_MARGIN - size, width: size, height: size },
    ];
}

export interface LadderOptions {
    now?: () => number;
    /** Consecutive blank probes before the first recovery step. */
    blankProbesToAct?: number;
    /** Consecutive capture timeouts that count as one blank probe. */
    timeoutsPerBlank?: number;
    /** Reloads this guard may issue over the window's lifetime. */
    maxReloads?: number;
    /** Minimum spacing between two guard-issued reloads. */
    reloadCooldownMs?: number;
}

/**
 * The recovery state machine, kept free of Electron so it can be unit-tested.
 * Feed it one probe outcome at a time; it answers with the action to take.
 */
export class BlankFrameLadder {
    private readonly now: () => number;
    private readonly blankProbesToAct: number;
    private readonly timeoutsPerBlank: number;
    private readonly maxReloads: number;
    private readonly reloadCooldownMs: number;
    private consecutiveBlank = 0;
    private consecutiveTimeouts = 0;
    private step = 0;
    private reloads = 0;
    private lastReloadAt = Number.NEGATIVE_INFINITY;

    constructor(options: LadderOptions = {}) {
        this.now = options.now ?? Date.now;
        this.blankProbesToAct = options.blankProbesToAct ?? 2;
        this.timeoutsPerBlank = options.timeoutsPerBlank ?? 3;
        this.maxReloads = options.maxReloads ?? 2;
        this.reloadCooldownMs = options.reloadCooldownMs ?? 60_000;
    }

    /** True while a recovery is in progress (a blank has been confirmed). */
    get recovering(): boolean {
        return this.step > 0;
    }

    get blankStreak(): number {
        return this.consecutiveBlank;
    }

    record(outcome: ProbeOutcome, rendererAlive: boolean): RecoveryAction | null {
        if (outcome === 'skipped') return null;
        if (outcome === 'painted') {
            this.consecutiveBlank = 0;
            this.consecutiveTimeouts = 0;
            this.step = 0;
            return null;
        }
        if (outcome === 'timeout') {
            this.consecutiveTimeouts += 1;
            if (this.consecutiveTimeouts < this.timeoutsPerBlank) return null;
            this.consecutiveTimeouts = 0;
        }
        this.consecutiveBlank += 1;
        if (this.consecutiveBlank < this.blankProbesToAct) return null;

        this.step += 1;
        if (this.step === 1) return 'invalidate';
        if (this.step === 2) return 'nudge';
        // A reload drops an unsent draft, so it is the last resort, and only
        // when the renderer is alive: a hung renderer is the watchdog's case
        // (its dialog lets the user choose), and reloading it would not paint
        // anything either.
        const t = this.now();
        if (rendererAlive && this.reloads < this.maxReloads && t - this.lastReloadAt >= this.reloadCooldownMs) {
            this.reloads += 1;
            this.lastReloadAt = t;
            return 'reload';
        }
        return 'report';
    }

    /** A fresh document starts the ladder over (the reload itself, or a user reload). */
    documentReplaced(): void {
        this.consecutiveBlank = 0;
        this.consecutiveTimeouts = 0;
        this.step = 0;
    }
}

export interface RepaintGuardDeps {
    /** The renderer's heartbeat has been seen recently (event loop alive). */
    rendererAlive: () => boolean;
    /** The renderer's last heartbeat said `document.visibilityState === 'visible'`. */
    rendererVisible: () => boolean;
    /** Diagnostics sink (Sentry + local log); evidence is numeric/boolean only. */
    report: (kind: string, evidence: Record<string, unknown>) => void;
    log?: (line: string) => void;
    /** Test seam: override the periodic probe interval. */
    periodicMs?: number;
}

const PERIODIC_PROBE_MS = 4_000;
const CAPTURE_TIMEOUT_MS = 3_000;
/** Time for the GPU process / compositor to come back before the first look. */
const AFTER_RESUME_DELAY_MS = 1_500;
const AFTER_SHOW_DELAY_MS = 700;
const AFTER_ACTION_DELAY_MS = 1_000;

export interface RepaintGuardHandle {
    /** Run one probe now (used by diagnostics); resolves with the outcome. */
    probe: (reason: string) => Promise<ProbeOutcome>;
    dispose: () => void;
}

/**
 * Arm the guard on a window. Meant for the transparent macOS main window;
 * an opaque window would show its background colour instead of the desktop
 * and never needs this.
 */
export function armWindowRepaintGuard(win: BrowserWindow, deps: RepaintGuardDeps): RepaintGuardHandle {
    const log = deps.log ?? ((line: string) => console.log(line));
    const tag = '[RepaintGuard]';
    const ladder = new BlankFrameLadder();
    let disposed = false;
    let probing: Promise<ProbeOutcome> | null = null;
    let scheduled: NodeJS.Timeout | null = null;
    // Set once a recovery action ran; cleared by the first painted frame after
    // it. Kept outside the ladder because a reload replaces the document (and
    // resets the ladder) before that frame is seen.
    let recoveryPending = false;

    const alive = () => !disposed && !win.isDestroyed();

    const capturePatch = async (rect: Rectangle): Promise<ProbeOutcome> => {
        let timer: NodeJS.Timeout | undefined;
        const timeout = new Promise<'timeout'>(resolve => {
            timer = setTimeout(() => resolve('timeout'), CAPTURE_TIMEOUT_MS);
        });
        try {
            const image = await Promise.race([win.webContents.capturePage(rect, { stayHidden: true }), timeout]);
            if (image === 'timeout') return 'timeout';
            if (image.isEmpty()) return 'blank';
            const { width, height } = image.getSize();
            return isBlankBitmap(image.toBitmap(), width, height) ? 'blank' : 'painted';
        } finally {
            if (timer) clearTimeout(timer);
        }
    };

    const runProbe = async (reason: string): Promise<ProbeOutcome> => {
        if (!alive()) return 'skipped';
        const contents = win.webContents;
        // Only a window the user can see, whose page also believes it is on
        // screen, is evidence of anything: a hidden/minimized window has no
        // frame by design, a loading or crashed page is someone else's case.
        if (!win.isVisible() || win.isMinimized() || !deps.rendererVisible() || contents.isLoading() || contents.isCrashed()) {
            return 'skipped';
        }
        const [width, height] = win.getContentSize();
        const rects = probeRects({ width, height });
        if (rects.length === 0) return 'skipped';

        const results = await Promise.all(rects.map(capturePatch));
        if (!alive()) return 'skipped';
        let outcome: ProbeOutcome;
        if (results.includes('painted')) outcome = 'painted';
        else if (results.every(r => r === 'timeout')) outcome = 'timeout';
        else outcome = 'blank';

        const rendererAlive = deps.rendererAlive();
        const action = ladder.record(outcome, rendererAlive);
        if (outcome === 'painted') {
            if (recoveryPending) {
                recoveryPending = false;
                log(`${tag} window paints again (${reason})`);
                deps.report('window-blank-frame-recovered', { reason });
            }
            return outcome;
        }
        if (outcome !== 'skipped') {
            log(`${tag} probe ${reason}: ${outcome} [${results.join(',')}] streak=${ladder.blankStreak} rendererAlive=${rendererAlive}`);
        }
        if (action) await applyAction(action, reason, results, rendererAlive);
        return outcome;
    };

    const applyAction = async (action: RecoveryAction, reason: string, patches: ProbeOutcome[], rendererAlive: boolean) => {
        if (!alive()) return;
        log(`${tag} blank frame confirmed (${reason}); recovery: ${action}`);
        deps.report('window-blank-frame', { reason, action, patches: patches.join(','), rendererAlive });
        recoveryPending = true;
        const contents = win.webContents;
        switch (action) {
            case 'invalidate':
                contents.invalidate();
                schedule('after-invalidate', AFTER_ACTION_DELAY_MS);
                break;
            case 'nudge': {
                // A 1px resize forces AppKit and the compositor to allocate a
                // fresh surface for the window; invalidate alone only redraws
                // into the surface Chromium believes it still has.
                const bounds = win.getBounds();
                win.setBounds({ ...bounds, width: bounds.width + 1 });
                setTimeout(() => {
                    if (alive()) win.setBounds(bounds);
                }, 60);
                schedule('after-nudge', AFTER_ACTION_DELAY_MS);
                break;
            }
            case 'reload':
                contents.reload();
                break;
            case 'report':
                // Out of moves: the report above carries the evidence. Keep
                // probing so a later recovery (e.g. the user's own reload) is
                // logged, but do not thrash.
                break;
        }
    };

    const probe = (reason: string): Promise<ProbeOutcome> => {
        if (probing) return probing;
        probing = runProbe(reason)
            .catch(error => {
                log(`${tag} probe ${reason} failed: ${error instanceof Error ? error.message : String(error)}`);
                return 'skipped' as const;
            })
            .finally(() => {
                probing = null;
            });
        return probing;
    };

    const schedule = (reason: string, delayMs: number) => {
        if (scheduled) clearTimeout(scheduled);
        scheduled = setTimeout(() => {
            scheduled = null;
            void probe(reason);
        }, delayMs);
    };

    // Layer 1: the events that are known to drop the frame. Repaint first,
    // ask questions later.
    const repaintSoon = (reason: string) => {
        if (!alive()) return;
        setTimeout(() => {
            if (!alive()) return;
            log(`${tag} ${reason}: invalidating window`);
            win.webContents.invalidate();
        }, 500);
        schedule(reason, AFTER_RESUME_DELAY_MS);
    };
    const onResume = () => repaintSoon('power-resume');
    const onUnlock = () => repaintSoon('screen-unlock');
    const onChildGone = (_event: Electron.Event, details: Electron.Details) => {
        if (details.type === 'GPU') repaintSoon(`gpu-${details.reason}`);
    };
    powerMonitor.on('resume', onResume);
    powerMonitor.on('unlock-screen', onUnlock);
    app.on('child-process-gone', onChildGone);

    const onShown = () => schedule('window-shown', AFTER_SHOW_DELAY_MS);
    const onFocus = () => schedule('window-focus', AFTER_SHOW_DELAY_MS);
    win.on('show', onShown);
    win.on('restore', onShown);
    win.on('focus', onFocus);
    const onLoad = () => ladder.documentReplaced();
    win.webContents.on('did-finish-load', onLoad);

    // Layer 2: the standing probe. This is what catches the "sent a message
    // and the window went see-through" path, which has no wake-up event.
    const periodic = setInterval(() => void probe('periodic'), deps.periodicMs ?? PERIODIC_PROBE_MS);
    periodic.unref();

    const dispose = () => {
        if (disposed) return;
        disposed = true;
        clearInterval(periodic);
        if (scheduled) clearTimeout(scheduled);
        powerMonitor.removeListener('resume', onResume);
        powerMonitor.removeListener('unlock-screen', onUnlock);
        app.removeListener('child-process-gone', onChildGone);
        if (!win.isDestroyed()) {
            win.removeListener('show', onShown);
            win.removeListener('restore', onShown);
            win.removeListener('focus', onFocus);
            win.webContents.removeListener('did-finish-load', onLoad);
        }
    };
    win.once('closed', dispose);

    return { probe, dispose };
}
