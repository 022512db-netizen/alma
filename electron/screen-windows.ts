/**
 * The phone's view of a Windows computer for screen-live.ts, in the shape
 * of screen-linux.ts's LinuxScreen. The server runs as the native app's
 * sidecar there, and the app (in the signed-in session) does the grabs and
 * the input: GDI captures, SendInput (desktop-native sl_winscreen.go),
 * reached through the capture host it registers (window-capture-native-host.ts).
 */

import { screen } from './headless/electron-shim';
import type { LinuxScreen, ScreenDisplay } from './screen-linux';
import {
    hasNativeHost,
    nativeScreenCloseWindow,
    nativeScreenFocusWindow,
    nativeScreenInput,
    nativeScreenShot,
    nativeScreenShotWindow,
    nativeScreenWindows,
} from './window-capture-native-host';

/** The monitors, as the app reports them (HMONITOR ids, sizes in DIPs). */
export async function windowsDisplays(): Promise<ScreenDisplay[]> {
    const all = screen.getAllDisplays().filter(d => typeof d.id === 'number');
    const primaryId = screen.getPrimaryDisplay()?.id;
    return all.map((d, i) => ({
        id: d.id,
        name: `Display ${i + 1}`,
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
        close: () => undefined,
        honorsCursor: true,
    };
}
