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
 * never starts it, except under the native desktop app.
 */
export function shouldAutoStartActivityRecorder(
    platform: NodeJS.Platform,
    arConfig: { enabled?: unknown } | null | undefined,
    env: Record<string, string | undefined> = process.env
): boolean {
    // The headless server has no desktop of its own to record: whatever screen
    // or keyboard it could reach belongs to whoever else is using the machine.
    // The native desktop app's server is headless too, but it runs on the
    // user's own desktop (ALMA_NATIVE_BUNDLE), as computer-use's does.
    if (env.ALMA_HEADLESS === '1' && env.ALMA_NATIVE_BUNDLE !== '1') return false;
    if (platform === 'linux') return arConfig?.enabled === true;
    return !(arConfig && arConfig.enabled === false);
}

/** Apps whose windows are never captured. Bundle ids as macOS reports them. */
export const DEFAULT_SENSITIVE_APPS: readonly string[] = [
    'com.apple.keychainaccess',
    'com.apple.Passwords',
    'com.1password.1password',
    'com.agilebits.onepassword7',
    'com.bitwarden.desktop',
    'com.lastpass.LastPass',
    'com.dashlane.dashlanephonefinal',
];

/** Default lists shipped before Passwords was added and Bitwarden's id was fixed (server; settings pages). */
const LEGACY_DEFAULT_SENSITIVE_APPS: readonly (readonly string[])[] = [
    [
        'com.apple.keychainaccess',
        'com.1password.1password',
        'com.agilebits.onepassword7',
        'org.bitwarden.desktop',
        'com.lastpass.LastPass',
        'com.dashlane.dashlanephonefinal',
    ],
    ['com.apple.keychainaccess', 'com.1password.1password', 'org.bitwarden.desktop', 'com.lastpass.LastPass'],
];

/**
 * A stored sensitive-apps list, brought up to date: an untouched old default
 * becomes today's default, and Bitwarden's wrong id (`org.bitwarden.desktop`,
 * which no app has — the app is `com.bitwarden.desktop`) is corrected in an
 * edited one. Returns the list itself when nothing changes.
 */
export function upgradeSensitiveApps(list: readonly string[]): readonly string[] {
    const sameSet = (a: readonly string[], b: readonly string[]) => a.length === b.length && b.every(x => a.includes(x));
    if (LEGACY_DEFAULT_SENSITIVE_APPS.some(legacy => sameSet(list, legacy))) return [...DEFAULT_SENSITIVE_APPS];
    if (!list.includes('org.bitwarden.desktop')) return list;
    const out: string[] = [];
    for (const id of list) {
        const fixed = id === 'org.bitwarden.desktop' ? 'com.bitwarden.desktop' : id;
        if (!out.includes(fixed)) out.push(fixed);
    }
    return out;
}

type Settings = Record<string, unknown>;

/**
 * settings.activityRecorder is the recorder's one stored config: the
 * settings pages write it, and PUT /api/activity-recorder/config merges into
 * it. Returns the settings with `partial` merged in and the sensitive-apps
 * list upgraded, or null when that changes nothing.
 */
export function mergeActivityRecorderSettings(settings: Settings, partial: Settings): Settings | null {
    const stored = settings.activityRecorder;
    const current: Settings = stored && typeof stored === 'object' && !Array.isArray(stored) ? (stored as Settings) : {};
    const next: Settings = { ...current, ...partial };
    if (Array.isArray(next.sensitiveApps)) {
        next.sensitiveApps = upgradeSensitiveApps(next.sensitiveApps.filter((x): x is string => typeof x === 'string'));
    }
    if (stored !== undefined && JSON.stringify(next) === JSON.stringify(current)) return null;
    if (stored === undefined && Object.keys(partial).length === 0) return null;
    return { ...settings, activityRecorder: next };
}
