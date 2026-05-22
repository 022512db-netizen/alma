import { app, ipcMain } from 'electron';
import { promises as fsp } from 'node:fs';
import path from 'node:path';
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
            mainWin.webContents.send('appshot-shortcut-fired', { requestId, capture: result });
        }
        return result;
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
}

if (app && typeof app.on === 'function') {
    app.on('before-quit', () => teardownAppshot());
}
