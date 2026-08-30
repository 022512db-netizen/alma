/**
 * macOS-only AppKit knobs Electron does not expose, via the prebuilt N-API
 * addon in native/macos-window (source + build.sh there).
 *
 * Used for the traffic lights: Alma draws its own (DOM) balls but keeps the
 * REAL buttons underneath at alpha ≈ 0 so hover/click/right-click carry the
 * system behaviour (Sequoia/Tahoe tiling popover included). Everything here
 * fails soft — when the addon is missing the caller falls back to plain DOM
 * controls with the native buttons hidden.
 */
import { app, type BrowserWindow } from 'electron';
import { existsSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

export interface MacosWindowNative {
    setStandardButtonsAlpha(handle: Buffer, alpha: number): boolean;
    standardButtonFrames(handle: Buffer): Array<{ x: number; y: number; width: number; height: number }>;
    setStandardButtonFrames(handle: Buffer, rects: Array<{ x: number; y: number; width: number; height: number }>): boolean;
    isMouseOverStandardButtons(handle: Buffer): boolean;
    showTilingMenu(handle: Buffer, x: number, y: number): boolean;
    installRightClickTilingMenu(handle: Buffer): boolean;
    removeRightClickTilingMenu(handle: Buffer): void;
}

// AppKit's _NSThemeWidget special-cases alphaValue == 0 in hitTest: (returns
// nil, i.e. the button stops receiving the mouse). 0.001 is invisible on any
// display and keeps the buttons hittable — measured, not assumed.
export const TRAFFIC_LIGHT_OVERLAY_ALPHA = 0.001;

let cached: MacosWindowNative | null | undefined;

function candidates(): string[] {
    const file = 'alma-macos-window.node';
    const out: string[] = [];
    if (process.resourcesPath) out.push(path.join(process.resourcesPath, 'native', file));
    try {
        const selfDir = path.dirname(fileURLToPath(import.meta.url));
        out.push(path.join(selfDir, '..', '..', 'native', 'macos-window', file), path.join(selfDir, '..', '..', '..', 'native', 'macos-window', file));
    } catch {
        /* bundling edge cases */
    }
    try {
        out.push(path.join(app.getAppPath(), 'native', 'macos-window', file));
    } catch {
        /* app not ready */
    }
    return out;
}

export function loadMacosWindowNative(): MacosWindowNative | null {
    if (cached !== undefined) return cached;
    cached = null;
    if (process.platform !== 'darwin') return null;
    const require = createRequire(import.meta.url);
    for (const p of candidates()) {
        if (!existsSync(p)) continue;
        try {
            const mod = require(p) as MacosWindowNative;
            if (typeof mod.setStandardButtonsAlpha === 'function') {
                cached = mod;
                return mod;
            }
        } catch (err) {
            console.warn(`[macosWindowNative] failed to load ${p}:`, err);
        }
    }
    console.warn('[macosWindowNative] addon not found — traffic lights fall back to DOM-only controls');
    return null;
}

function handleOf(win: BrowserWindow): Buffer | null {
    try {
        return win.isDestroyed() ? null : win.getNativeWindowHandle();
    } catch {
        return null;
    }
}

/**
 * Turn the window's real traffic lights into an invisible, still-hittable
 * overlay and bind right-click on them to the system tiling menu. Returns
 * false when the addon is unavailable or the window has no native buttons.
 */
export function enableTrafficLightOverlay(win: BrowserWindow): boolean {
    const native = loadMacosWindowNative();
    const handle = native ? handleOf(win) : null;
    if (!native || !handle) return false;
    try {
        if (!native.setStandardButtonsAlpha(handle, TRAFFIC_LIGHT_OVERLAY_ALPHA)) return false;
        native.installRightClickTilingMenu(handle);
        win.once('closed', () => {
            // handle is a raw pointer; the window is gone by now — the
            // monitor holds only a weak reference and self-disables.
        });
        return true;
    } catch (err) {
        console.warn('[macosWindowNative] enableTrafficLightOverlay failed:', err);
        return false;
    }
}

export function isMouseOverTrafficLights(win: BrowserWindow): boolean {
    const native = loadMacosWindowNative();
    const handle = native ? handleOf(win) : null;
    if (!native || !handle) return false;
    try {
        return native.isMouseOverStandardButtons(handle);
    } catch {
        return false;
    }
}

export function trafficLightFrames(win: BrowserWindow): Array<{ x: number; y: number; width: number; height: number }> {
    const native = loadMacosWindowNative();
    const handle = native ? handleOf(win) : null;
    if (!native || !handle) return [];
    try {
        return native.standardButtonFrames(handle);
    } catch {
        return [];
    }
}

/** Move the native buttons onto the given content rects (top-left origin). */
export function setTrafficLightFrames(win: BrowserWindow, rects: Array<{ x: number; y: number; width: number; height: number }>): boolean {
    const native = loadMacosWindowNative();
    const handle = native ? handleOf(win) : null;
    if (!native || !handle) return false;
    try {
        return native.setStandardButtonFrames(handle, rects);
    } catch {
        return false;
    }
}

/** Pop the system tiling menu at content coordinates (top-left origin). */
export function showTilingMenu(win: BrowserWindow, x: number, y: number): boolean {
    const native = loadMacosWindowNative();
    const handle = native ? handleOf(win) : null;
    if (!native || !handle) return false;
    try {
        return native.showTilingMenu(handle, x, y);
    } catch {
        return false;
    }
}
