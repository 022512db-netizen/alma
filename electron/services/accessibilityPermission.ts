/**
 * Accessibility Permission service — Permiso-style flow for macOS.
 *
 * macOS only grants AX trust if the *signed bundled app* (Alma.app) asks
 * for it from its main process. Our Swift child helpers can't trigger
 * the prompt with the right attribution — that has to come from the
 * Electron main process via Electron's `systemPreferences` API.
 *
 * This module owns:
 *   - status check (cheap, pure: isTrustedAccessibilityClient(false))
 *   - the request flow: open System Settings deeplink + show our overlay
 *   - a poller that fires events when trust state flips, so callers can
 *     auto-dismiss UI and retry the operation that needed permission.
 *
 * The overlay window itself lives in main.ts; this service is the
 * headless brain.
 */

import { systemPreferences, shell, BrowserWindow } from 'electron';

const SETTINGS_DEEPLINK = 'x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?Privacy_Accessibility';

export type AccessibilityStatus = 'granted' | 'denied' | 'unsupported';

let watchTimer: NodeJS.Timeout | null = null;
let lastObservedStatus: AccessibilityStatus | null = null;
const watchListeners = new Set<(status: AccessibilityStatus) => void>();

/**
 * Cheap synchronous trust check. Does NOT prompt the user.
 *
 * On non-macOS returns 'unsupported' (we have no equivalent flow on
 * Windows/Linux yet — UI Automation / AT-SPI will need their own paths).
 */
export function getAccessibilityStatus(): AccessibilityStatus {
    if (process.platform !== 'darwin') return 'unsupported';
    return systemPreferences.isTrustedAccessibilityClient(false) ? 'granted' : 'denied';
}

/**
 * Open the System Settings → Privacy → Accessibility pane directly. This
 * is the same deeplink Permiso uses; macOS Sonoma+ resolves it cleanly.
 */
export async function openAccessibilitySettings(): Promise<void> {
    if (process.platform !== 'darwin') return;
    await shell.openExternal(SETTINGS_DEEPLINK);
}

/**
 * Trigger Apple's standard "X wants to control your computer" prompt.
 * The prompt attributes to the calling process — i.e. Alma.app, since
 * we're calling from main. Returns the post-call status (which is
 * usually 'denied' the first time because the user hasn't acted yet).
 *
 * Generally prefer `startPermissionFlow` below — that one drives the
 * polished overlay; this is just the system-level fallback.
 */
export function triggerSystemPrompt(): AccessibilityStatus {
    if (process.platform !== 'darwin') return 'unsupported';
    const trusted = systemPreferences.isTrustedAccessibilityClient(true);
    return trusted ? 'granted' : 'denied';
}

/**
 * Subscribe to trust-state changes. Returns a disposer.
 *
 * The poller starts on first listener and stops when the last one detaches.
 * It checks every 1500ms (cheap call, no IPC needed).
 */
export function watchAccessibilityStatus(listener: (status: AccessibilityStatus) => void): () => void {
    if (process.platform !== 'darwin') {
        listener('unsupported');
        return () => {};
    }
    watchListeners.add(listener);
    // Fire current value immediately so callers don't have to also call get*.
    const current = getAccessibilityStatus();
    lastObservedStatus = current;
    listener(current);
    if (!watchTimer) {
        watchTimer = setInterval(() => {
            const status = getAccessibilityStatus();
            if (status === lastObservedStatus) return;
            lastObservedStatus = status;
            for (const l of watchListeners) {
                try {
                    l(status);
                } catch (err) {
                    console.error('[accessibility] listener error:', err);
                }
            }
        }, 1500);
    }
    return () => {
        watchListeners.delete(listener);
        if (watchListeners.size === 0 && watchTimer) {
            clearInterval(watchTimer);
            watchTimer = null;
            lastObservedStatus = null;
        }
    };
}

/**
 * Broadcast the current AX status to a specific window. Fires once
 * immediately, then on every change until the window is destroyed.
 */
export function pipeStatusToWindow(win: BrowserWindow, channel = 'accessibility:status-changed'): () => void {
    const send = (status: AccessibilityStatus) => {
        if (win.isDestroyed()) return;
        try {
            win.webContents.send(channel, status);
        } catch {
            /* ignore */
        }
    };
    const off = watchAccessibilityStatus(send);
    win.on('closed', off);
    return off;
}
