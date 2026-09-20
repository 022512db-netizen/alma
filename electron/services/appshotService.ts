import { app, ipcMain } from 'electron';
import { promises as fsp } from 'node:fs';
import path from 'node:path';
import { ensureOverlayReady, playAppshotFlyOverlay, teardownAppshotOverlay } from './appshotOverlay';
import { playShutterNow } from './appshotSound';
import {
    computerUseManager,
    type AppshotCaptureResult,
    type AppshotFrontmostWindow,
    type AppshotHotkey,
    type AppshotMonitorEvent,
} from '../tools/computerUseManager';
import { getMainWindow } from '../main-window-ref';

/**
 * Appshot service — Alma's "double-modifier press → grab the frontmost window
 * and attach it to the next chat message" feature. 1:1 mirror of Codex's
 * Appshots, including the hotkey vocabulary (`DoubleCommand` / `DoubleOption`
 * / `DoubleShift`) so analytics, docs, and user mental model line up.
 *
 * Wiring:
 *   - Hotkey monitor is owned by the AlmaComputerUse Swift daemon
 *     (`BareModifierMonitor`). It pushes `appshot.monitor` events back via
 *     the same Unix socket; ComputerUseManager routes them here.
 *   - On `down`: we capture the user's frontmost window via Swift daemon
 *     (`appshot_capture`), then dispatch to the main chat window. The
 *     renderer attaches the result to the composer as a pending appshot.
 *   - Setting persistence lives in app_settings JSON under
 *     `appshots.hotkey`. Re-arming happens at service start and whenever
 *     the user changes the setting.
 *
 * Platform: macOS only (Swift daemon is mac-only and the bare-modifier
 * monitor is built on CGEventTap).
 */

export type AppshotState = {
    supported: boolean;
    platform: NodeJS.Platform;
    configuredHotkey: AppshotHotkey | null;
    isActive: boolean;
    /** Surfaced to the renderer when daemon arming fails (e.g. AX permission
     *  not granted, daemon unreachable). Settings UI shows this verbatim. */
    error?: { code: string; message: string } | null;
};

class AppshotService {
    private currentHotkey: AppshotHotkey | null = null;
    private unsubscribe: (() => void) | null = null;
    /** Single-flight: ignore a second `down` event while one capture is in flight. */
    private capturingNow = false;
    /** Debounce flag so a burst of socket-close events schedules only one re-arm. */
    private rearmScheduled = false;
    /** Last setHotkey/restore error, surfaced through getState() so the Settings
     *  page can show "AX permission missing" or "daemon unreachable" instead of
     *  silently leaving the hotkey unconfigured. */
    private lastError: { code: string; message: string } | null = null;

    isSupported(): boolean {
        return process.platform === 'darwin' && computerUseManager.isAvailable();
    }

    getState(): AppshotState {
        return {
            supported: this.isSupported(),
            platform: process.platform,
            configuredHotkey: this.currentHotkey,
            isActive: this.unsubscribe != null && this.currentHotkey != null,
            error: this.lastError,
        };
    }

    /**
     * Fire-and-forget daemon prewarm. The first ever appshot RPC has to
     * spawn the Swift helper (NSApplication + CGEventTap + Unix-socket
     * accept), which can take ~1-3s on a cold disk. Calling this at app
     * startup + Settings-page mount keeps the user-visible hotkey flow
     * snappy. Safe to call repeatedly — `ensureConnected()` short-circuits
     * if a connection already exists.
     */
    async prewarm(): Promise<{ ok: boolean; error?: string }> {
        if (!this.isSupported()) return { ok: false, error: 'unsupported_platform' };
        // Pre-spawn the overlay window in parallel with the daemon ping.
        // This is what eliminates the 100-300ms BrowserWindow creation
        // cost on the first hotkey press — by the time the user hits
        // the shortcut, the overlay is loaded and waiting.
        void ensureOverlayReady().catch(err => {
            process.stderr.write(`[appshot] ensureOverlayReady failed: ${String(err)}\n`);
        });
        try {
            await computerUseManager.ping();
            return { ok: true };
        } catch (err) {
            const msg = err instanceof Error ? err.message : String(err);
            return { ok: false, error: msg };
        }
    }

    /**
     * Restore the configured hotkey at app start. Caller passes whatever the
     * settings store has for `appshots.hotkey`. If null/undefined, nothing
     * is armed — the user has to opt in.
     */
    async restore(hotkey: AppshotHotkey | null): Promise<AppshotState> {
        if (!this.isSupported()) {
            this.currentHotkey = null;
            return this.getState();
        }
        if (hotkey == null) {
            await this.disarm();
            return this.getState();
        }
        return this.setHotkey(hotkey);
    }

    async setHotkey(hotkey: AppshotHotkey | null): Promise<AppshotState> {
        if (!this.isSupported()) {
            this.currentHotkey = null;
            this.lastError = {
                code: 'unsupported_platform',
                message: 'Appshots requires macOS and the Alma Computer Use helper.',
            };
            return this.getState();
        }

        if (hotkey == null) {
            await this.disarm();
            return this.getState();
        }

        // Switch atomically. The Swift daemon side handles the case where
        // we're already armed for a different hotkey (tears down, rebuilds).
        if (this.unsubscribe == null) {
            const offMonitor = computerUseManager.onAppshotMonitorEvent(e => this.handleEvent(e));
            // The screenshot path returns within ~50ms but the AX text
            // tree can take 100ms-1s on apps like Mail. Daemon emits
            // axText via the `appshot.update` channel out-of-band; we
            // forward to the main chat window so the hidden context
            // gets backfilled before the user submits.
            const offUpdate = computerUseManager.onAppshotUpdateEvent(u => {
                const win = getMainWindow();
                if (!win || win.isDestroyed()) return;
                win.webContents.send('appshot-context-update', {
                    imagePath: u.imagePath,
                    axText: u.axText,
                });
            });
            // The CGEventTap lives inside the Swift daemon process. If the
            // daemon dies (crash/kill — idle-shutdown is suppressed while a
            // monitor is armed, see Daemon.swift), the tap dies with it and
            // the hotkey silently stops working. Re-arm on the next reconnect.
            // This survives the disconnect itself (we only tear it down on an
            // intentional disarm), so it can fire on each future drop.
            const offDisconnect = computerUseManager.onDisconnect(() => this.handleDaemonDisconnect());
            this.unsubscribe = () => {
                offMonitor();
                offUpdate();
                offDisconnect();
            };
        }
        try {
            const result = await computerUseManager.appshotMonitorStart(hotkey);
            if (result.started) {
                this.currentHotkey = hotkey;
                this.lastError = null;
            } else {
                // Don't lie about state — the user picked a hotkey but the
                // daemon refused to arm it (most common reason: Accessibility
                // permission not granted to Alma Computer Use). Leave
                // currentHotkey untouched (so a previous valid arm survives a
                // re-attempt) and surface the error.
                process.stderr.write(`[appshot] monitor failed to start: ${result.error ?? '(no message)'}\n`);
                this.lastError = {
                    code: result.supported ? 'monitor_refused' : 'ax_not_granted',
                    message: result.error ?? 'The Appshots hotkey monitor could not start.',
                };
                if (this.unsubscribe) {
                    this.unsubscribe();
                    this.unsubscribe = null;
                }
            }
        } catch (err) {
            const msg = err instanceof Error ? err.message : String(err);
            process.stderr.write(`[appshot] monitor start error: ${msg}\n`);
            this.lastError = { code: 'daemon_unreachable', message: msg };
            if (this.unsubscribe) {
                this.unsubscribe();
                this.unsubscribe = null;
            }
        }
        return this.getState();
    }

    private async disarm(): Promise<void> {
        // Clear state and detach listeners FIRST. The stop RPC below can race
        // with the daemon dying (e.g. during app quit); detaching the
        // disconnect listener and nulling currentHotkey up front guarantees
        // that race can't schedule a stray re-arm.
        if (this.unsubscribe) {
            this.unsubscribe();
            this.unsubscribe = null;
        }
        this.currentHotkey = null;
        this.lastError = null;
        try {
            await computerUseManager.appshotMonitorStop();
        } catch {
            /* daemon may be down — fine */
        }
    }

    /**
     * Manually trigger an appshot — same flow as the hotkey path, used by
     * the menu item / IPC test path. Returns the capture result so the
     * caller can inspect; renderer receives it via the same
     * `appshot-shortcut-fired` IPC.
     */
    async captureNow(): Promise<AppshotCaptureResult | null> {
        if (!this.isSupported()) return null;
        if (this.capturingNow) return null;
        this.capturingNow = true;
        try {
            // Manual trigger path: no cached frontmost — dispatchCapture
            // will query it itself.
            return await this.dispatchCapture();
        } finally {
            this.capturingNow = false;
        }
    }

    /**
     * Re-arm the hotkey monitor after the daemon socket drops. The daemon
     * stays alive while a monitor is armed (idle-shutdown is suppressed), so
     * this only fires on a genuine crash/kill — but when it does, nothing else
     * re-spawns the daemon (Appshots is a passive listener that never sends
     * RPCs), so without this the hotkey would stay dead until the user toggled
     * the setting or relaunched Alma.
     */
    private handleDaemonDisconnect(): void {
        // Nothing armed (or intentionally disarmed) → no reason to re-arm.
        if (this.currentHotkey == null) return;
        if (this.rearmScheduled) return;
        this.rearmScheduled = true;
        // Brief delay: let the dead daemon fully exit and avoid a tight
        // respawn loop if it's crash-looping. The first appshotMonitorStart
        // after this re-spawns the daemon (via ensureConnected) and re-creates
        // the CGEventTap.
        setTimeout(() => {
            this.rearmScheduled = false;
            const hotkey = this.currentHotkey;
            if (hotkey == null) return;
            void computerUseManager
                .appshotMonitorStart(hotkey)
                .then(result => {
                    if (result.started) {
                        this.lastError = null;
                        process.stderr.write('[appshot] re-armed hotkey monitor after daemon reconnect\n');
                    } else {
                        process.stderr.write(`[appshot] re-arm refused: ${result.error ?? '(no message)'}\n`);
                    }
                })
                .catch(err => {
                    // Daemon still unreachable. Leave currentHotkey set so a
                    // later reconnect or manual toggle can retry.
                    process.stderr.write(`[appshot] re-arm failed: ${String(err)}\n`);
                });
        }, 1500);
    }

    private handleEvent(e: AppshotMonitorEvent) {
        if (e.type !== 'down') return;
        if (this.capturingNow) return;
        // INSTANT audio feedback — fires before the daemon round-trip + SCK
        // capture (which together take ~300-500ms). Without this the user
        // perceives a sluggish delay between key press and any feedback.
        playShutterNow();
        this.capturingNow = true;
        // Don't await — we want to release the event handler thread fast.
        void this.dispatchCapture(e.frontmost)
            .catch(err => {
                process.stderr.write(`[appshot] capture error: ${String(err)}\n`);
            })
            .finally(() => {
                this.capturingNow = false;
            });
    }

    /**
     * Capture pipeline:
     *   1. Resolve frontmost (excluding Alma itself).
     *   2. ScreenCaptureKit shot + AX text via Swift daemon.
     *   3. Persist image to user-data /appshots dir.
     *   4. Notify the main chat window via IPC `appshot-shortcut-fired`
     *      with the full payload. The renderer attaches it to the composer.
     */
    private async dispatchCapture(cachedFrontmost?: AppshotFrontmostWindow): Promise<AppshotCaptureResult | null> {
        const mainWin = getMainWindow();
        const requestId = `appshot-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;

        // Tell the renderer a capture is starting — so it can show a
        // pending chip immediately (mirrors Codex's `onCaptureStarted`).
        mainWin?.webContents.send('appshot-shortcut-starting', { requestId });

        // Prefer the frontmost snapshot captured by the Swift monitor at
        // the exact instant the hotkey fired — that snapshot pre-dates
        // any focus changes from Alma coming forward, and the daemon
        // round-trip to re-query would just add ~50ms of latency.
        let target: AppshotFrontmostWindow;
        if (cachedFrontmost && cachedFrontmost.found && cachedFrontmost.bundleIdentifier) {
            target = cachedFrontmost;
        } else {
            try {
                target = await computerUseManager.appshotFrontmost('com.yetone.alma');
            } catch (err) {
                process.stderr.write(`[appshot] frontmost lookup failed: ${String(err)}\n`);
                mainWin?.webContents.send('appshot-shortcut-failed', { requestId, reason: 'frontmost_lookup_failed' });
                return null;
            }
        }
        if (!target.found || target.bundleIdentifier == null) {
            mainWin?.webContents.send('appshot-shortcut-failed', { requestId, reason: 'no_target' });
            return null;
        }

        const outDir = path.join(app.getPath('userData'), 'appshots');
        try {
            await fsp.mkdir(outDir, { recursive: true });
        } catch {
            /* mkdir -p */
        }

        let result: AppshotCaptureResult;
        try {
            result = await computerUseManager.appshotCapture({
                bundle: target.bundleIdentifier,
                pid: target.pid,
                window_id: target.windowId ?? undefined,
                out_dir: outDir,
            });
        } catch (err) {
            process.stderr.write(`[appshot] capture failed: ${String(err)}\n`);
            mainWin?.webContents.send('appshot-shortcut-failed', {
                requestId,
                reason: 'capture_failed',
                message: String(err),
            });
            return null;
        }

        // Fly-to-composer overlay. With the persistent overlay + fast
        // capture, the whole animation kicks within ~50-100ms of the
        // hotkey, so we can bring Alma's main window forward immediately
        // (right after sound + first WAAPI keyframe). The overlay is
        // screen-saver-level so it draws above the main window during
        // the fly.
        const overlayMs = 1100;
        const srcFrame = target.windowFrame ?? null;
        const dataUrl = srcFrame ? await this.imagePathToDataUrl(result.imagePath) : null;
        let destFrameScreen: { x: number; y: number; width: number; height: number } | null = null;
        let overlayStarted = false;
        if (srcFrame && dataUrl && mainWin && !mainWin.isDestroyed()) {
            try {
                destFrameScreen = await this.measureComposerDestFrame(mainWin);
                if (!destFrameScreen) {
                    const winBounds = mainWin.getBounds();
                    const destW = 132;
                    const destH = 132;
                    const margin = 32;
                    destFrameScreen = {
                        x: winBounds.x + winBounds.width - destW - margin,
                        y: winBounds.y + winBounds.height - destH - margin,
                        width: destW,
                        height: destH,
                    };
                }
                // Fire-and-forget: animation runs in parallel with the
                // chip materialisation below. Errors in the overlay
                // pipeline are sugar — they shouldn't block the attach.
                overlayStarted = true;
                void playAppshotFlyOverlay({
                    requestId,
                    sourceFrameScreen: srcFrame,
                    destFrameScreen,
                    imageDataUrl: dataUrl,
                    appIconDataUrl: result.app.iconDataURL ?? null,
                    durationMs: overlayMs,
                }).catch(err => {
                    process.stderr.write(`[appshot] overlay error: ${String(err)}\n`);
                });
            } catch (err) {
                process.stderr.write(`[appshot] overlay error: ${String(err)}\n`);
            }
        }

        // Bring Alma forward immediately. With prewarm + fast capture the
        // overlay's first frame composites in lockstep with this, so the
        // user sees: hotkey → shutter sound + shot lift-off + alma sliding
        // in to receive it, all within ~150ms.
        //
        // macOS Spaces caveat: if alma's window is assigned to a Space
        // OTHER than the one the user is currently on, a plain show()/focus()
        // makes macOS swap the user over to alma's Space — disruptive, since
        // they're trying to capture something on THIS Space. Temporarily
        // flip the window to "visible on all workspaces" so show() puts it
        // on the active Space instead, then revert on the next blur so the
        // user's normal Space pinning resumes once they click away.
        if (mainWin && !mainWin.isDestroyed()) {
            // `skipTransformProcessType` on BOTH calls: the default does a
            // UIElement→Foreground process-type round trip, and every such
            // trip can leave a ghost Alma tile in the Dock (see pipStack.ts).
            if (process.platform === 'darwin' && !mainWin.isVisibleOnAllWorkspaces()) {
                mainWin.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true, skipTransformProcessType: true });
                const revert = () => {
                    if (!mainWin.isDestroyed()) {
                        mainWin.setVisibleOnAllWorkspaces(false, { skipTransformProcessType: true });
                    }
                    mainWin.removeListener('blur', revert);
                };
                mainWin.once('blur', revert);
            }
            if (mainWin.isMinimized()) mainWin.restore();
            mainWin.show();
            mainWin.focus();
        }

        // Time the chip materialisation to land at ~85% of the overlay
        // animation (the moment the flying shot reaches the dest rect
        // and begins its snap-bloom). Two earlier attempts bracketed
        // the sweet spot:
        //   - 75% delay → chip pause AFTER overlay faded ("卡一下")
        //   - 0% delay (immediate) → chip appears 700-800ms BEFORE
        //                            overlay arrives (user complaint:
        //                            chip already there when shot is
        //                            still in flight)
        //
        // Picking 65% gives the renderer ~720ms-(typical 250ms render)
        // = chip materialises right as the overlay's snap-bloom plays,
        // so visually the flying shot "deposits" into the chip. The
        // snap-bloom + final fade together span 85-100% (~165ms) which
        // masks small per-system render-speed variance.
        if (mainWin && !mainWin.isDestroyed()) {
            if (overlayStarted) {
                const fireDelay = Math.round(overlayMs * 0.65);
                setTimeout(() => {
                    const win = getMainWindow();
                    if (!win || win.isDestroyed()) return;
                    win.webContents.send('appshot-shortcut-fired', { requestId, capture: result });
                }, fireDelay);
            } else {
                mainWin.webContents.send('appshot-shortcut-fired', { requestId, capture: result });
            }
        }
        return result;
    }

    private async imagePathToDataUrl(p: string): Promise<string | null> {
        try {
            const bytes = await fsp.readFile(p);
            return 'data:image/jpeg;base64,' + bytes.toString('base64');
        } catch {
            return null;
        }
    }

    /**
     * Ask the renderer for the screen-coord rect of the chat composer's
     * drop-target wrapper (`[data-appshot-drop-target]`). The fly-to-composer
     * animation lands here so the screenshot visibly slides INTO the input
     * box, not just to a heuristic lower-right anchor.
     *
     * We retry a handful of times (the hero composer on Main.tsx mounts a
     * tick after the `navigate('/')` we issue in useAppshotShortcut.onStarting),
     * and clamp the landing zone to a chip-sized rect aligned to the top-left
     * of the composer — that's where new attachment chips actually appear.
     */
    private async measureComposerDestFrame(mainWin: Electron.BrowserWindow): Promise<{ x: number; y: number; width: number; height: number } | null> {
        // CSS px == DIP on macOS Electron, so screenX/screenY + getBoundingClientRect()
        // composes directly with BrowserWindow.getBounds()/screen.* which also use DIP.
        //
        // PromptInputAttachments renders ABOVE the textarea — when the
        // shot arrives and the chip materialises, the composer GROWS by
        // ~64px (12px pt-3 row padding + 40px size-10 thumbnail + 12px
        // chip py-1.5 + the chip's own gap). Crucially, where that
        // growth goes depends on how the composer is anchored:
        //
        //   - Chat page composer: parent is `flex flex-col h-full` with
        //     messages list flex-1 + composer below + pb-3, so the
        //     composer is bottom-pinned. Growing by 64px pushes top UP
        //     by 64px (bottom is fixed at viewport-12).
        //   - Hero composer (Main.tsx): inside a vertically-centered
        //     flex-col-items-center column inside an items-center parent.
        //     Growth distributes symmetrically — top up by ~32px.
        //   - Top-anchored composer (none in alma today): top stable,
        //     bottom grows down.
        //
        // The PREVIOUS implementation measured composer.top BEFORE the
        // chip materialised and added (12 + 6 + 20) = 38 — which on the
        // Chat page landed 64px BELOW the real future chip position
        // (visually the shot dropped into the textarea instead of the
        // attachment row). Now we detect anchoring via the gap between
        // composer.bottom and viewport.bottom, predict the future
        // composer.top, and centre a 56x56 landing rect on the future
        // first-chip-thumbnail centre.
        const probe = `(() => {
            const el = document.querySelector('[data-appshot-drop-target]');
            if (!el) return null;
            const r = el.getBoundingClientRect();
            if (r.width < 80 || r.height < 40) return null;
            const bottomGap = window.innerHeight - r.bottom;
            // 64px ≈ pt-3 (12) + chip thumbnail box height (py-1.5 6 + size-10 40 + py-1.5 6 = 52).
            // upShift = how much composer.top will move UP when the row materialises.
            let upShift;
            if (bottomGap < 80) upShift = 64;          // bottom-pinned (Chat page)
            else upShift = 32;                          // centered hero (Main.tsx) — symmetric growth
            const futureComposerTop = r.top - upShift;
            const chipSide = 56;
            // form has rounded-xl border (1px), no padding. Then attachment row's
            // px-3 (12) + chip's pl-2 (8) + size-10/2 (20) = 41 from r.left.
            // Vertically: border(1) + pt-3(12) + py-1.5(6) + size-10/2(20) = 39 from
            // futureComposerTop (≈ form.top after row materialises).
            const thumbCenterX = r.left + 41;
            const thumbCenterY = futureComposerTop + 39;
            return {
                x: thumbCenterX - chipSide / 2 + window.screenX,
                y: thumbCenterY - chipSide / 2 + window.screenY,
                width: chipSide,
                height: chipSide,
            };
        })()`;
        for (let i = 0; i < 5; i++) {
            try {
                const r = (await mainWin.webContents.executeJavaScript(probe, true)) as {
                    x: number;
                    y: number;
                    width: number;
                    height: number;
                } | null;
                if (r && Number.isFinite(r.x) && Number.isFinite(r.y) && r.width > 0 && r.height > 0) {
                    return r;
                }
            } catch {
                /* tolerate — fall through to retry */
            }
            await new Promise(res => setTimeout(res, 80));
        }
        return null;
    }
}

export const appshotService = new AppshotService();

/**
 * Wire up the IPC handlers used by the renderer settings page +
 * shortcut-window. These are intentionally thin — the service owns state.
 */
export function registerAppshotIpc(): void {
    ipcMain.handle('appshot:get-state', () => appshotService.getState());
    ipcMain.handle('appshot:set-hotkey', async (_evt, hotkey: AppshotHotkey | null) => {
        return appshotService.setHotkey(hotkey);
    });
    ipcMain.handle('appshot:capture-now', async () => {
        const r = await appshotService.captureNow();
        return r != null;
    });
    ipcMain.handle('appshot:prewarm', async () => appshotService.prewarm());
}

export function teardownAppshot(): void {
    // Stop the monitor so the CGEventTap doesn't outlive Alma.
    void appshotService.setHotkey(null).catch(() => {});
    teardownAppshotOverlay();
}

if (app && typeof app.on === 'function') {
    app.on('before-quit', () => teardownAppshot());
}
