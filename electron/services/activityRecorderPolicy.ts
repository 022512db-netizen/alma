/**
 * Pure policy helpers for the Activity Recorder — no Electron imports so the
 * decisions stay unit-testable on any platform.
 *
 * Background (Linux): on a Wayland session Electron's
 * `desktopCapturer.getSources()` cannot grab the screen silently — every call
 * routes through the xdg-desktop-portal screen-share picker, which pops an
 * interactive "Share screen" dialog. A recorder that snapshots on a timer
 * would spam that dialog every few seconds, so screen capture must be treated
 * as unavailable there.
 */

/** Detect a Wayland session from the standard environment variables. */
export function isWaylandSession(env: Record<string, string | undefined> = process.env): boolean {
    const sessionType = (env.XDG_SESSION_TYPE || '').trim().toLowerCase();
    if (sessionType === 'wayland') return true;
    if (sessionType === 'x11') return false;
    return !!env.WAYLAND_DISPLAY;
}

/**
 * True when calling `desktopCapturer.getSources()` would open an interactive
 * system dialog instead of grabbing the screen silently.
 */
export function screenCaptureWouldPrompt(platform: NodeJS.Platform = process.platform, env: Record<string, string | undefined> = process.env): boolean {
    return platform === 'linux' && isWaylandSession(env);
}

/**
 * Whether the recorder should start automatically at app launch.
 *
 * macOS/Windows keep the historical default-on behavior (only an explicit
 * `enabled: false` opts out). Linux is opt-in: screen grabs either prompt on
 * every capture (Wayland) or silently record the whole desktop (X11), so the
 * user must explicitly turn the recorder on in settings. The headless server
 * never starts it.
 */
export function shouldAutoStartActivityRecorder(
    platform: NodeJS.Platform,
    arConfig: { enabled?: unknown } | null | undefined,
    env: Record<string, string | undefined> = process.env
): boolean {
    // The headless server has no desktop of its own to record: whatever screen
    // or keyboard it could reach belongs to whoever else is using the machine.
    if (env.ALMA_HEADLESS === '1') return false;
    if (platform === 'linux') return arConfig?.enabled === true;
    return !(arConfig && arConfig.enabled === false);
}
