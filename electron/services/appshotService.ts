import { app, ipcMain } from 'electron';
import { promises as fsp } from 'node:fs';
import { spawn } from 'node:child_process';
import path from 'node:path';
import { playAppshotFlyOverlay, teardownAppshotOverlay } from './appshotOverlay';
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

/**
 * Soft chime when the appshot lands — uses the system "Glass" sound that
 * ships with macOS at a well-known path. Fire-and-forget via `afplay`
 * (single-purpose audio CLI built into macOS, low overhead). Falls back
 * silently if the file or binary is missing; the visual feedback alone is
 * still meaningful.
 *
 * macOS-only; the caller already gates Appshots on `process.platform`.
 */
function playAppshotChime(): void {
    if (process.platform !== 'darwin') return;
    try {
        // -v 0.5 keeps the chime present but not jarring against the
        // simultaneous overlay animation.
        const child = spawn('/usr/bin/afplay', ['-v', '0.5', '/System/Library/Sounds/Glass.aiff'], {
            stdio: 'ignore',
            detached: true,
        });
        child.on('error', () => {
            /* afplay missing — ignore */
        });
        child.unref();
    } catch {
        /* tolerate */
    }
}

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
            this.unsubscribe = computerUseManager.onAppshotMonitorEvent(e => this.handleEvent(e));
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
        try {
            await computerUseManager.appshotMonitorStop();
        } catch {
            /* daemon may be down — fine */
        }
        if (this.unsubscribe) {
            this.unsubscribe();
            this.unsubscribe = null;
        }
        this.currentHotkey = null;
        this.lastError = null;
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
            return await this.dispatchCapture();
        } finally {
            this.capturingNow = false;
        }
    }

    private handleEvent(e: AppshotMonitorEvent) {
        if (e.type !== 'down') return;
        if (this.capturingNow) return;
        this.capturingNow = true;
        // Don't await — we want to release the event handler thread fast.
        void this.dispatchCapture()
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
    private async dispatchCapture(): Promise<AppshotCaptureResult | null> {
        const mainWin = getMainWindow();
        const requestId = `appshot-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;

        // Tell the renderer a capture is starting — so it can show a
        // pending chip immediately (mirrors Codex's `onCaptureStarted`).
        mainWin?.webContents.send('appshot-shortcut-starting', { requestId });

        // Resolve the target FIRST so we know what to shoot — and so we
        // can skip if the frontmost app is Alma itself.
        let target: AppshotFrontmostWindow;
        try {
            target = await computerUseManager.appshotFrontmost('com.yetone.alma');
        } catch (err) {
            process.stderr.write(`[appshot] frontmost lookup failed: ${String(err)}\n`);
            mainWin?.webContents.send('appshot-shortcut-failed', { requestId, reason: 'frontmost_lookup_failed' });
            return null;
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

        // Audio feedback — soft "Glass" tone the moment the capture lands.
        // Plays in lockstep with the overlay's lift-off (the WAAPI animation
        // starts as soon as the dest frame is measured a few ms later), so
        // the sound and the visible "shot taken" beat coincide. Fire-and-
        // forget; failure to find afplay is non-fatal.
        playAppshotChime();

        // Fly-to-composer overlay first — 1:1 mirror of Codex's NSWindow
        // transition. We deliberately DO NOT bring the main window forward
        // up front: if we did, it would cover the source app right as the
        // shot is supposed to "lift off" from it. Instead:
        //   1. Open the overlay at the source window's screen frame.
        //   2. Wait until the overlay reports the WAAPI animation has
        //      actually begun (image decoded, two RAFs landed).
        //   3. Bring the main window forward in lockstep with the lift-off
        //      so by the time the shot reaches the destination chip, the
        //      composer is visible there.
        //   4. Land the chip in the composer just as the overlay dissolves.
        const overlayMs = 620;
        const srcFrame = target.windowFrame ?? null;
        const dataUrl = srcFrame ? await this.imagePathToDataUrl(result.imagePath) : null;
        let overlayHandle: { started: Promise<void>; closed: Promise<void> } | null = null;
        let destFrameScreen: { x: number; y: number; width: number; height: number } | null = null;
        if (srcFrame && dataUrl && mainWin && !mainWin.isDestroyed()) {
            try {
                // Ask the renderer for the actual composer drop-target rect.
                // ChatComposer + Main.tsx hero composer both tag their wrapper
                // with [data-appshot-drop-target]. We retry briefly because the
                // hero composer may have just mounted (after a navigate to '/'
                // when target='new'). Fall back to a heuristic lower-right
                // anchor if the renderer doesn't expose the element.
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
                overlayHandle = await playAppshotFlyOverlay({
                    requestId,
                    sourceFrameScreen: srcFrame,
                    destFrameScreen,
                    imageDataUrl: dataUrl,
                    durationMs: overlayMs,
                });
            } catch (err) {
                process.stderr.write(`[appshot] overlay error: ${String(err)}\n`);
            }
        }

        if (overlayHandle) {
            // Wait for the overlay to actually start moving, THEN bring
            // the Alma window forward. This is the timing that makes the
            // shot feel like it's flying into Alma rather than appearing
            // out of nowhere.
            await overlayHandle.started;
            if (mainWin && !mainWin.isDestroyed()) {
                if (mainWin.isMinimized()) mainWin.restore();
                mainWin.show();
                mainWin.focus();
            }
            // Land the chip in the composer about when the overlay's
            // alpha is near zero (~75% through the animation).
            const fireDelay = Math.round(overlayMs * 0.75);
            setTimeout(() => {
                if (mainWin && !mainWin.isDestroyed()) {
                    mainWin.webContents.send('appshot-shortcut-fired', { requestId, capture: result });
                }
            }, fireDelay);
        } else {
            // No overlay path (no source frame / no image) — bring main
            // forward immediately and fire the chip without animation.
            if (mainWin && !mainWin.isDestroyed()) {
                if (mainWin.isMinimized()) mainWin.restore();
                mainWin.show();
                mainWin.focus();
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
        const probe = `(() => {
            const el = document.querySelector('[data-appshot-drop-target]');
            if (!el) return null;
            const r = el.getBoundingClientRect();
            if (r.width < 80 || r.height < 40) return null;
            const chip = Math.min(132, Math.max(80, Math.min(r.width, r.height)));
            // Land in the top-left of the composer's content padding — that's
            // where the attachment chips render (px-3 pt-3 inside PromptInput).
            return {
                x: r.left + 12 + window.screenX,
                y: r.top + 12 + window.screenY,
                width: chip,
                height: chip,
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
