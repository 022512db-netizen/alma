import { app, ipcMain } from 'electron';
import { promises as fsp } from 'node:fs';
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

export type AppshotState = {
    supported: boolean;
    platform: NodeJS.Platform;
    configuredHotkey: AppshotHotkey | null;
    isActive: boolean;
};

class AppshotService {
    private currentHotkey: AppshotHotkey | null = null;
    private unsubscribe: (() => void) | null = null;
    /** Single-flight: ignore a second `down` event while one capture is in flight. */
    private capturingNow = false;

    isSupported(): boolean {
        return process.platform === 'darwin' && computerUseManager.isAvailable();
    }

    getState(): AppshotState {
        return {
            supported: this.isSupported(),
            platform: process.platform,
            configuredHotkey: this.currentHotkey,
            isActive: this.unsubscribe != null && this.currentHotkey != null,
        };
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
            if (!result.started) {
                process.stderr.write(`[appshot] monitor failed to start: ${result.error ?? '(no message)'}\n`);
            }
            this.currentHotkey = hotkey;
        } catch (err) {
            process.stderr.write(`[appshot] monitor start error: ${String(err)}\n`);
            this.currentHotkey = null;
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

        // Force the main window forward so the user sees their input ready.
        if (mainWin && !mainWin.isDestroyed()) {
            if (mainWin.isMinimized()) mainWin.restore();
            mainWin.show();
            mainWin.focus();
        }

        // Fly-to-composer overlay — 1:1 mirror of Codex's NSWindow transition.
        // We delay the "fired" IPC by the overlay length so the chip lands in
        // the composer at the moment the flying image fades into it. Source
        // frame comes from the target window's AX bounds; destination frame
        // is a heuristic anchor near the composer (bottom-right of the main
        // window — close enough to the attachment tray without needing a
        // renderer round-trip).
        const overlayMs = 550;
        const srcFrame = target.windowFrame ?? null;
        if (srcFrame && mainWin && !mainWin.isDestroyed()) {
            try {
                const dataUrl = await this.imagePathToDataUrl(result.imagePath);
                if (dataUrl) {
                    const winBounds = mainWin.getBounds();
                    // Anchor a small chip at the lower-right of the main window
                    // — that's where the composer attachment row lives.
                    const destW = 120;
                    const destH = 120;
                    const margin = 24;
                    const destFrameScreen = {
                        x: winBounds.x + winBounds.width - destW - margin,
                        y: winBounds.y + winBounds.height - destH - margin,
                        width: destW,
                        height: destH,
                    };
                    // SCK on macOS reports window frames in AX space; that
                    // happens to coincide with Electron's screen coords on
                    // primary display. For multi-display setups the daemon
                    // already returns AX values which Electron's `screen`
                    // module reads back consistently.
                    await playAppshotFlyOverlay({
                        requestId,
                        sourceFrameScreen: srcFrame,
                        destFrameScreen,
                        imageDataUrl: dataUrl,
                        durationMs: overlayMs,
                    });
                }
            } catch (err) {
                // Animation is sugar — don't let a failure block the actual
                // attach. The chip will still appear, just without the fly.
                process.stderr.write(`[appshot] overlay error: ${String(err)}\n`);
            }
        }

        // Land the chip in the composer right as the overlay finishes
        // dissolving. ~80% of the overlay length is when alpha drops to
        // near-zero, matching Codex's timing.
        const fireDelay = Math.round(overlayMs * 0.8);
        setTimeout(
            () => {
                if (mainWin && !mainWin.isDestroyed()) {
                    mainWin.webContents.send('appshot-shortcut-fired', { requestId, capture: result });
                }
            },
            srcFrame ? fireDelay : 0
        );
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
}

export function teardownAppshot(): void {
    // Stop the monitor so the CGEventTap doesn't outlive Alma.
    void appshotService.setHotkey(null).catch(() => {});
    teardownAppshotOverlay();
}

if (app && typeof app.on === 'function') {
    app.on('before-quit', () => teardownAppshot());
}
