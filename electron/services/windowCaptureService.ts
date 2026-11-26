import { app, clipboard, dialog, ipcMain, nativeImage, screen } from '../headless/electron-shim';
import { promises as fsp } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { randomUUID } from 'node:crypto';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import type { BrowserWindow } from '../headless/electron-shim';
const getMainWindow = (): BrowserWindow | null => null;

const execFileAsync = promisify(execFile);

/**
 * Window Capture service — "screenshot Alma's own window, beautifully".
 *
 * Unlike Appshots (which grabs the *user's* frontmost window through the
 * Swift daemon), this feature only captures Alma's own BrowserWindow. On
 * macOS it prefers `screencapture -l` for the native WindowServer shadow and
 * edge, falling back to `webContents.capturePage()` (which needs no OS
 * permission at all) when that fails. The renderer owns the interesting parts:
 * it applies DOM-level privacy redaction (sidebar thread titles become
 * skeleton bars) before asking us for pixels, then composites the raw shot
 * onto a background (solid color / user wallpaper / transparent) with
 * padding, rounded corners and a window shadow on a canvas.
 *
 * This file owns everything that needs main-process powers:
 *   - taking the raw page capture
 *   - clipboard writes and the save-file dialog
 *   - the managed custom-wallpaper file (a single file under userData; the
 *     renderer can only ever read *that* file back, never arbitrary paths)
 *   - the headless bridge used by `POST /api/window-capture` (and therefore
 *     `alma capture`): main asks the renderer to run the exact same
 *     redact→capture→compose pipeline and waits for the finished PNG.
 */

/** Options forwarded verbatim to the renderer pipeline for headless captures. */
export interface HeadlessCaptureOptions {
    /** Redact sidebar thread titles (default true for headless captures). */
    redact?: boolean;
    /** CSS color, 'transparent', or 'wallpaper' (the managed custom image). */
    background?: string;
    /** Logical px of padding around the window (default: renderer's saved preference). */
    padding?: number;
    /** Draw the window drop shadow (default true). */
    shadow?: boolean;
}

interface PendingHeadlessRequest {
    resolve: (dataUrl: string) => void;
    reject: (error: Error) => void;
    timer: NodeJS.Timeout;
}

const HEADLESS_CAPTURE_TIMEOUT_MS = 20_000;
/** Managed wallpaper file (extension varies with the picked image type). */
const WALLPAPER_BASENAME = 'window-capture-wallpaper';
const WALLPAPER_EXTENSIONS = ['.png', '.jpg', '.jpeg', '.webp'];
const MAX_WALLPAPER_BYTES = 32 * 1024 * 1024;

const pendingHeadlessRequests = new Map<string, PendingHeadlessRequest>();

function wallpaperCandidates(): string[] {
    const dir = app.getPath('userData');
    return WALLPAPER_EXTENSIONS.map(ext => path.join(dir, `${WALLPAPER_BASENAME}${ext}`));
}

async function findWallpaperPath(): Promise<string | null> {
    for (const candidate of wallpaperCandidates()) {
        try {
            await fsp.access(candidate);
            return candidate;
        } catch {
            /* keep looking */
        }
    }
    return null;
}

async function removeStoredWallpaper(): Promise<void> {
    await Promise.all(
        wallpaperCandidates().map(candidate =>
            fsp.unlink(candidate).catch(() => {
                /* absent is fine */
            })
        )
    );
}

function mimeTypeForExtension(ext: string): string {
    switch (ext.toLowerCase()) {
        case '.jpg':
        case '.jpeg':
            return 'image/jpeg';
        case '.webp':
            return 'image/webp';
        default:
            return 'image/png';
    }
}

async function readWallpaperAsDataUrl(): Promise<string | null> {
    const wallpaperPath = await findWallpaperPath();
    if (!wallpaperPath) return null;
    try {
        const buffer = await fsp.readFile(wallpaperPath);
        return `data:${mimeTypeForExtension(path.extname(wallpaperPath))};base64,${buffer.toString('base64')}`;
    } catch (error) {
        console.warn('[WindowCapture] failed to read stored wallpaper:', error);
        return null;
    }
}

function dataUrlToPngBuffer(dataUrl: string): Buffer {
    const image = nativeImage.createFromDataURL(dataUrl);
    if (image.isEmpty()) {
        throw new Error('Received an empty image');
    }
    return image.toPNG();
}

/** `Alma 2026-08-18 at 14.30.45.png` — mirrors the macOS screenshot naming vibe. */
export function defaultCaptureFileName(now: Date = new Date()): string {
    const pad = (n: number) => String(n).padStart(2, '0');
    const date = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
    const time = `${pad(now.getHours())}.${pad(now.getMinutes())}.${pad(now.getSeconds())}`;
    return `Alma ${date} at ${time}.png`;
}

/**
 * Ask the renderer to run the full capture pipeline (redact → capturePage →
 * compose) and hand back the finished PNG data URL. Used by the HTTP API /
 * CLI. Rejects if the main window is missing or the renderer doesn't answer
 * in time (e.g. it's showing a crash page).
 */
export async function captureComposedViaRenderer(options: HeadlessCaptureOptions): Promise<string> {
    const win = getMainWindow();
    if (!win) {
        throw new Error('Alma main window is not available');
    }
    const requestId = randomUUID();
    return new Promise<string>((resolve, reject) => {
        const timer = setTimeout(() => {
            pendingHeadlessRequests.delete(requestId);
            reject(new Error('Timed out waiting for the window capture to complete'));
        }, HEADLESS_CAPTURE_TIMEOUT_MS);
        pendingHeadlessRequests.set(requestId, { resolve, reject, timer });
        win.webContents.send('window-capture:request', { requestId, options });
    });
}

/**
 * macOS: capture our own window via `/usr/sbin/screencapture -l <windowID>`.
 * WindowServer composites the result — native shadow, native anti-aliased
 * edge and corner radius — onto a transparent PNG, which is exactly the part
 * a synthetic canvas shadow can never quite fake (this is also how the
 * window looks in Raycast-style captures). DOM redaction still applies: the
 * capture reads the window's painted contents.
 *
 * Throws on any failure; the caller falls back to `capturePage()`.
 */
async function captureNativeWindowPng(windowId: string): Promise<Buffer> {
    const tmpFile = path.join(os.tmpdir(), `alma-window-capture-${randomUUID()}.png`);
    try {
        await execFileAsync('/usr/sbin/screencapture', ['-x', '-t', 'png', '-l', windowId, tmpFile], { timeout: 8_000 });
        const buffer = await fsp.readFile(tmpFile);
        if (buffer.length === 0) {
            throw new Error('screencapture produced an empty file');
        }
        return buffer;
    } finally {
        await fsp.unlink(tmpFile).catch(() => {});
    }
}

/** CGWindowID from Electron's media source id ("window:12345:0"). */
function cgWindowIdFor(win: Electron.BrowserWindow): string | null {
    try {
        const parts = win.getMediaSourceId().split(':');
        return parts.length >= 2 && /^\d+$/.test(parts[1]) ? parts[1] : null;
    } catch {
        return null;
    }
}

let throttlingRestoreTimer: NodeJS.Timeout | null = null;

/**
 * Occluded windows have their compositor throttled, so the renderer's
 * requestAnimationFrame (which the capture pipeline uses to flush redaction
 * styles into a painted frame) can stall. `begin` lifts throttling for the
 * duration of one capture; the page handler (and a safety timer, in case the
 * renderer dies mid-capture) restores it.
 */
function restoreBackgroundThrottling(): void {
    if (throttlingRestoreTimer) {
        clearTimeout(throttlingRestoreTimer);
        throttlingRestoreTimer = null;
    }
    const win = getMainWindow();
    if (win && !win.isDestroyed()) {
        try {
            win.webContents.setBackgroundThrottling(true);
        } catch {
            /* window torn down mid-capture */
        }
    }
}

export function registerWindowCaptureIpc(): void {
    ipcMain.handle('window-capture:begin', () => {
        const win = getMainWindow();
        if (!win || win.isDestroyed()) return { ok: false as const };
        try {
            win.webContents.setBackgroundThrottling(false);
        } catch {
            /* non-fatal: the renderer's frame-wait has its own timeout */
        }
        if (throttlingRestoreTimer) clearTimeout(throttlingRestoreTimer);
        throttlingRestoreTimer = setTimeout(restoreBackgroundThrottling, 15_000);
        return { ok: true as const };
    });

    // Raw pixels of Alma's own window. Prefers the native WindowServer
    // capture on macOS (real shadow/edge baked into the alpha); falls back
    // to webContents.capturePage() — which needs no OS permission at all —
    // everywhere else or when screencapture fails (e.g. Screen Recording
    // permission missing).
    ipcMain.handle('window-capture:page', async (_event, opts?: { preferNative?: boolean }) => {
        try {
            const win = getMainWindow();
            if (!win || win.isDestroyed()) {
                return { ok: false as const, error: 'main-window-unavailable' };
            }
            // A minimized window has no frames to capture — fail fast with a
            // clear reason instead of handing back a stale or empty bitmap
            // (the CLI surfaces this message directly). Merely-occluded
            // windows are fine: `begin` lifted background throttling.
            if (win.isMinimized()) {
                return { ok: false as const, error: 'The Alma window is minimized — restore it and try again' };
            }
            if (!win.isVisible()) {
                return { ok: false as const, error: 'The Alma window is hidden — show it and try again' };
            }
            const display = screen.getDisplayMatching(win.getBounds());
            const scaleFactor = display.scaleFactor || 1;

            if (process.platform === 'darwin' && opts?.preferNative !== false) {
                const windowId = cgWindowIdFor(win);
                if (windowId) {
                    try {
                        const buffer = await captureNativeWindowPng(windowId);
                        return {
                            ok: true as const,
                            dataUrl: `data:image/png;base64,${buffer.toString('base64')}`,
                            scaleFactor,
                            native: true as const,
                        };
                    } catch (error) {
                        console.warn('[WindowCapture] native capture failed, falling back to capturePage:', error);
                    }
                }
            }

            const image = await win.webContents.capturePage();
            if (image.isEmpty()) {
                return { ok: false as const, error: 'empty-capture' };
            }
            return {
                ok: true as const,
                dataUrl: image.toDataURL(),
                scaleFactor,
                native: false as const,
            };
        } catch (error) {
            console.error('[WindowCapture] capturePage failed:', error);
            return { ok: false as const, error: error instanceof Error ? error.message : 'capture-failed' };
        } finally {
            restoreBackgroundThrottling();
        }
    });

    ipcMain.handle('window-capture:copy', (_event, dataUrl: string) => {
        try {
            const image = nativeImage.createFromDataURL(dataUrl);
            if (image.isEmpty()) {
                return { ok: false as const, error: 'empty-image' };
            }
            clipboard.writeImage(image);
            return { ok: true as const };
        } catch (error) {
            console.error('[WindowCapture] clipboard write failed:', error);
            return { ok: false as const, error: error instanceof Error ? error.message : 'copy-failed' };
        }
    });

    ipcMain.handle('window-capture:save', async (_event, payload: { dataUrl: string; defaultFileName?: string }) => {
        const win = getMainWindow();
        try {
            const buffer = dataUrlToPngBuffer(payload.dataUrl);
            const fileName = payload.defaultFileName || defaultCaptureFileName();
            const dialogOptions = {
                title: 'Save Capture',
                defaultPath: path.join(app.getPath('desktop'), fileName),
                filters: [{ name: 'PNG Image', extensions: ['png'] }],
            };
            const result = win && !win.isDestroyed() ? await dialog.showSaveDialog(win, dialogOptions) : await dialog.showSaveDialog(dialogOptions);
            if (result.canceled || !result.filePath) {
                return { ok: true as const, canceled: true as const };
            }
            await fsp.writeFile(result.filePath, buffer);
            return { ok: true as const, canceled: false as const, filePath: result.filePath };
        } catch (error) {
            console.error('[WindowCapture] save failed:', error);
            return { ok: false as const, error: error instanceof Error ? error.message : 'save-failed' };
        }
    });

    // Custom wallpaper management. The picked file is *copied* into a single
    // managed slot under userData; `get-wallpaper` only ever reads that slot,
    // so this never becomes an arbitrary-file-read primitive for the renderer.
    ipcMain.handle('window-capture:pick-wallpaper', async () => {
        const win = getMainWindow();
        const dialogOptions = {
            title: 'Choose Background Image',
            properties: ['openFile'] as Array<'openFile'>,
            filters: [{ name: 'Images', extensions: ['png', 'jpg', 'jpeg', 'webp'] }],
        };
        const result = win && !win.isDestroyed() ? await dialog.showOpenDialog(win, dialogOptions) : await dialog.showOpenDialog(dialogOptions);
        if (result.canceled || result.filePaths.length === 0) {
            return { ok: true as const, canceled: true as const };
        }
        const sourcePath = result.filePaths[0];
        try {
            const stat = await fsp.stat(sourcePath);
            if (stat.size > MAX_WALLPAPER_BYTES) {
                return { ok: false as const, error: 'image-too-large' };
            }
            const ext = path.extname(sourcePath).toLowerCase();
            const normalizedExt = WALLPAPER_EXTENSIONS.includes(ext) ? ext : '.png';
            await removeStoredWallpaper();
            const destination = path.join(app.getPath('userData'), `${WALLPAPER_BASENAME}${normalizedExt}`);
            await fsp.copyFile(sourcePath, destination);
            const dataUrl = await readWallpaperAsDataUrl();
            if (!dataUrl) {
                return { ok: false as const, error: 'wallpaper-read-failed' };
            }
            return { ok: true as const, canceled: false as const, dataUrl };
        } catch (error) {
            console.error('[WindowCapture] wallpaper pick failed:', error);
            return { ok: false as const, error: error instanceof Error ? error.message : 'wallpaper-pick-failed' };
        }
    });

    ipcMain.handle('window-capture:get-wallpaper', async () => {
        const dataUrl = await readWallpaperAsDataUrl();
        return dataUrl ? { ok: true as const, dataUrl } : { ok: false as const };
    });

    ipcMain.handle('window-capture:clear-wallpaper', async () => {
        await removeStoredWallpaper();
        return { ok: true as const };
    });

    // Completion of a headless (HTTP/CLI-initiated) capture. Only requestIds
    // we handed out are accepted; anything else is silently dropped.
    ipcMain.handle('window-capture:result', (_event, payload: { requestId: string; ok: boolean; dataUrl?: string; error?: string }) => {
        const pending = pendingHeadlessRequests.get(payload.requestId);
        if (!pending) return;
        pendingHeadlessRequests.delete(payload.requestId);
        clearTimeout(pending.timer);
        if (payload.ok && payload.dataUrl) {
            pending.resolve(payload.dataUrl);
        } else {
            pending.reject(new Error(payload.error || 'Window capture failed'));
        }
    });
}
