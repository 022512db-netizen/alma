/**
 * Settings → Remote Access → Advanced → "Lock the computer again when the
 * phone leaves" (settings.screen.relockWhenPhoneLeaves). A computer the
 * phone unlocked is locked again once the phone has gone (screen-live.ts
 * scheduleRelock); turned off, it stays unlocked, so the agents working on
 * it can keep using the screen (X: @JasonLeeForOnly).
 */

/** The setting in a settings object; anything but an explicit false keeps the re-lock. */
export function relockWhenPhoneLeaves(settings: unknown): boolean {
    if (!settings || typeof settings !== 'object') return true;
    const screen = (settings as { screen?: unknown }).screen;
    if (!screen || typeof screen !== 'object') return true;
    return (screen as { relockWhenPhoneLeaves?: unknown }).relockWhenPhoneLeaves !== false;
}

/** The stored settings JSON's setting; unreadable settings keep the re-lock. */
export function relockWhenPhoneLeavesIn(settingsData: string | undefined | null): boolean {
    if (!settingsData) return true;
    try {
        return relockWhenPhoneLeaves(JSON.parse(settingsData));
    } catch {
        return true;
    }
}
