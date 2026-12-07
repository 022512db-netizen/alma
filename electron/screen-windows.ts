/**
 * The phone's view of a Windows computer for screen-live.ts, in the shape
 * of screen-linux.ts's LinuxScreen. The server runs as the native app's
 * sidecar there, and the app (in the signed-in session) does the grabs and
 * the input: GDI captures, SendInput (desktop-native sl_winscreen.go),
 * reached through the capture host it registers (window-capture-native-host.ts).
 * The lock screen, the sign-in box and UAC prompts are Winlogon's, which no
 * app can see or drive: with the Alma Screen service installed (Settings →
 * Remote Access → Unlock from phone), the app reaches them through it, and
 * the phone unlocks Windows as it does a Mac.
 */

import { screen } from './headless/electron-shim';
import type { LinuxScreen, ScreenDisplay } from './screen-linux';
import {
    hasNativeHost,
    nativeScreenCloseWindow,
    nativeScreenFocusWindow,
    nativeScreenInput,
    nativeScreenLock,
    nativeScreenShot,
    nativeScreenShotWindow,
    nativeScreenState,
    nativeScreenUnlock,
    nativeScreenWindows,
} from './window-capture-native-host';

/** The monitors, as the app reports them (HMONITOR ids, sizes in DIPs). */
export async function windowsDisplays(): Promise<ScreenDisplay[]> {
    const all = screen.getAllDisplays().filter(d => typeof d.id === 'number');
    const primaryId = screen.getPrimaryDisplay()?.id;
    // The app names each by its adapter (a remote-desktop tool's virtual
    // display among them, Discord: SongRenShuo); an older app's label is
    // the bare device name (\\.\DISPLAY1), which tells nobody anything.
    const labels = all.map(d => (typeof d.label === 'string' && d.label && !d.label.startsWith('\\\\') ? d.label : ''));
    return all.map((d, i) => ({
        id: d.id,
        name: labels[i] ? (labels.filter(l => l === labels[i]).length > 1 ? `${labels[i]} ${i + 1}` : labels[i]) : `Display ${i + 1}`,
        width: d.bounds.width,
        height: d.bounds.height,
        scale: d.scaleFactor || 1,
        primary: d.id === primaryId,
    }));
}

/** This computer's screen and input, or why there are none. */
export async function openWindowsScreen(): Promise<(LinuxScreen & { honorsCursor: true }) | { problem: string }> {
    if (!hasNativeHost()) return { problem: 'Open the Alma app on this computer to stream and control its screen' };
    return {
        shot: ({ maxWidth, quality, displayId, cursor }) => nativeScreenShot({ maxWidth, quality, displayId, cursor: cursor !== false }),
        input: args => nativeScreenInput(args),
        displays: windowsDisplays,
        windows: ({ icons, thumbWidth }) => nativeScreenWindows({ icons, thumbWidth }),
        shotWindow: ({ windowId, maxWidth, quality, cursor }) => nativeScreenShotWindow({ windowId, maxWidth, quality, cursor: cursor !== false }),
        focusWindow: windowId => nativeScreenFocusWindow(windowId),
        closeWindow: windowId => nativeScreenCloseWindow(windowId),
        // The lock screen, through the Alma Screen service (internal/secdesk).
        sessionState: () => nativeScreenState(),
        unlock: password => nativeScreenUnlock(password),
        lock: () => nativeScreenLock(),
        close: () => undefined,
        honorsCursor: true,
    };
}
