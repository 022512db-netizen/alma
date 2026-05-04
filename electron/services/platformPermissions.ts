/**
 * platformPermissions — unified surface over the OS permissions Alma needs.
 *
 * The existing accessibilityPermission.ts owns the Permiso-style overlay
 * flow (drag-to-add, System Settings tracking, spring animation). This
 * module sits one level above: it gives the renderer a single API to
 * enumerate every permission Alma cares about, render a checklist, and
 * trigger a request without each surface having to know which IPC channel
 * goes with which permission.
 *
 * Today it covers:
 *   - accessibility   (delegates to accessibilityPermission.startFlow)
 *   - screen_recording (CGRequestScreenCaptureAccess via systemPreferences)
 *
 * On non-darwin, items[] is empty and supported=false — the screen
 * still renders (with a "no permissions required on $platform" message),
 * but there's nothing to grant.
 */

import { systemPreferences, shell, BrowserWindow } from 'electron';
import { getAccessibilityStatus } from './accessibilityPermission';

export type PermissionKey = 'accessibility' | 'screen_recording';

export interface PermissionItem {
    key: PermissionKey;
    label: string;
    description: string;
    granted: boolean;
    /** True if the user can act on this row right now (button shows). */
    actionable: boolean;
    /** Custom button label; falls back to "Grant" in the renderer. */
    actionLabel?: string;
    /** Required permissions are needed for "all granted" to flip true. */
    required: boolean;
}

export interface PlatformPermissions {
    platform: NodeJS.Platform;
    /** False on platforms where we don't have a permission story yet. */
    supported: boolean;
    items: PermissionItem[];
}

const SR_DEEPLINK = 'x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?Privacy_ScreenCapture';

/**
 * Cheap getter — call this on demand from IPC; do not cache. macOS can
 * flip these states asynchronously while the user is in System Settings.
 */
export function getPlatformPermissions(): PlatformPermissions {
    if (process.platform !== 'darwin') {
        // Linux/Windows have no equivalent unified prompt today. We surface
        // an empty list so the renderer can show the "all set" affordance
        // rather than a broken card.
        return { platform: process.platform, supported: false, items: [] };
    }

    const ax = getAccessibilityStatus() === 'granted';
    const sr = systemPreferences.getMediaAccessStatus('screen') === 'granted';

    const items: PermissionItem[] = [
        {
            key: 'accessibility',
            label: 'Accessibility',
            description: 'Lets Alma read the focused window so QuickChat can answer questions about whatever you’re looking at.',
            granted: ax,
            actionable: !ax,
            actionLabel: 'Grant',
            required: true,
        },
        {
            key: 'screen_recording',
            label: 'Screen Recording',
            description: 'Lets Alma capture the active screen for visual context — needed for tools that look at images of the page or app.',
            granted: sr,
            actionable: !sr,
            actionLabel: 'Grant',
            required: true,
        },
    ];

    return { platform: 'darwin', supported: true, items };
}

/**
 * Open the System Settings pane that owns this permission. Used by the
 * "Grant" button when we can't trigger the system prompt directly (e.g.
 * Screen Recording on macOS Sonoma will only re-prompt after a relaunch
 * once the user has denied once — the pane is the actionable fallback).
 */
export async function openPermissionSettings(key: PermissionKey): Promise<void> {
    if (process.platform !== 'darwin') return;
    if (key === 'accessibility') {
        await shell.openExternal('x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?Privacy_Accessibility');
    } else if (key === 'screen_recording') {
        await shell.openExternal(SR_DEEPLINK);
    }
}

/**
 * Trigger Apple's first-time prompt for screen recording. Returns the
 * post-call status. On platforms older than 10.15 this is a no-op and
 * we report 'unsupported'.
 */
export function requestScreenRecording(): 'granted' | 'denied' | 'unsupported' {
    if (process.platform !== 'darwin') return 'unsupported';
    try {
        // Electron exposes this since v13. The call itself triggers TCC if
        // status is not-determined; for already-denied it returns false
        // immediately and we open Settings as the fallback path.
        type SP = typeof systemPreferences & { askForMediaAccess?: (t: 'screen') => Promise<boolean> };
        const sp = systemPreferences as SP;
        if (sp.askForMediaAccess) {
            // fire-and-forget — caller should poll via the watcher.
            void sp.askForMediaAccess('screen').catch(() => {});
        }
        return systemPreferences.getMediaAccessStatus('screen') === 'granted' ? 'granted' : 'denied';
    } catch {
        return 'unsupported';
    }
}

// ---------------------------------------------------------------------------
// Watcher: emits the full PlatformPermissions snapshot whenever any item flips.
// ---------------------------------------------------------------------------

let watchTimer: NodeJS.Timeout | null = null;
let lastSerialized: string | null = null;
const watchListeners = new Set<(perms: PlatformPermissions) => void>();

export function watchPlatformPermissions(listener: (perms: PlatformPermissions) => void): () => void {
    watchListeners.add(listener);
    const current = getPlatformPermissions();
    lastSerialized = serialize(current);
    listener(current);

    if (!watchTimer) {
        watchTimer = setInterval(() => {
            const next = getPlatformPermissions();
            const serialized = serialize(next);
            if (serialized === lastSerialized) return;
            lastSerialized = serialized;
            for (const l of watchListeners) {
                try {
                    l(next);
                } catch (err) {
                    console.error('[platformPermissions] listener error:', err);
                }
            }
        }, 1500);
    }

    return () => {
        watchListeners.delete(listener);
        if (watchListeners.size === 0 && watchTimer) {
            clearInterval(watchTimer);
            watchTimer = null;
            lastSerialized = null;
        }
    };
}

function serialize(p: PlatformPermissions): string {
    return p.items.map(i => `${i.key}:${i.granted ? 1 : 0}`).join('|');
}

/**
 * Forward live snapshots into a renderer window. Disposes when the window
 * closes. Mirrors pipeStatusToWindow() in accessibilityPermission.
 */
export function pipePermissionsToWindow(win: BrowserWindow, channel = 'permissions:status-changed'): () => void {
    const send = (perms: PlatformPermissions) => {
        if (win.isDestroyed()) return;
        try {
            win.webContents.send(channel, perms);
        } catch {
            /* ignore */
        }
    };
    const off = watchPlatformPermissions(send);
    win.on('closed', off);
    return off;
}
