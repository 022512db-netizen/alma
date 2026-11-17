import { describe, expect, it } from 'vitest';

import {
    DEFAULT_SENSITIVE_APPS,
    isWaylandSession,
    mergeActivityRecorderSettings,
    screenCaptureWouldPrompt,
    shouldAutoStartActivityRecorder,
    upgradeSensitiveApps,
} from './activityRecorderPolicy';

describe('isWaylandSession', () => {
    it('detects wayland via XDG_SESSION_TYPE', () => {
        expect(isWaylandSession({ XDG_SESSION_TYPE: 'wayland' })).toBe(true);
        expect(isWaylandSession({ XDG_SESSION_TYPE: 'Wayland ' })).toBe(true);
    });

    it('trusts an explicit x11 session type even when WAYLAND_DISPLAY leaks through', () => {
        // XWayland-less X11 sessions can still have WAYLAND_DISPLAY exported
        // by a login manager; the session type is the authoritative signal.
        expect(isWaylandSession({ XDG_SESSION_TYPE: 'x11', WAYLAND_DISPLAY: 'wayland-0' })).toBe(false);
    });

    it('falls back to WAYLAND_DISPLAY when session type is missing', () => {
        expect(isWaylandSession({ WAYLAND_DISPLAY: 'wayland-0' })).toBe(true);
        expect(isWaylandSession({})).toBe(false);
    });
});

describe('screenCaptureWouldPrompt', () => {
    it('only prompts on linux wayland', () => {
        expect(screenCaptureWouldPrompt('linux', { XDG_SESSION_TYPE: 'wayland' })).toBe(true);
        expect(screenCaptureWouldPrompt('linux', { XDG_SESSION_TYPE: 'x11' })).toBe(false);
        expect(screenCaptureWouldPrompt('darwin', { XDG_SESSION_TYPE: 'wayland' })).toBe(false);
        expect(screenCaptureWouldPrompt('win32', {})).toBe(false);
    });
});

describe('shouldAutoStartActivityRecorder', () => {
    it('keeps default-on behavior for macOS and Windows', () => {
        expect(shouldAutoStartActivityRecorder('darwin', undefined)).toBe(true);
        expect(shouldAutoStartActivityRecorder('darwin', {})).toBe(true);
        expect(shouldAutoStartActivityRecorder('darwin', { enabled: true })).toBe(true);
        expect(shouldAutoStartActivityRecorder('darwin', { enabled: false })).toBe(false);
        expect(shouldAutoStartActivityRecorder('win32', undefined)).toBe(true);
        expect(shouldAutoStartActivityRecorder('win32', { enabled: false })).toBe(false);
    });

    it('requires an explicit opt-in on linux', () => {
        expect(shouldAutoStartActivityRecorder('linux', undefined)).toBe(false);
        expect(shouldAutoStartActivityRecorder('linux', {})).toBe(false);
        expect(shouldAutoStartActivityRecorder('linux', { enabled: false })).toBe(false);
        expect(shouldAutoStartActivityRecorder('linux', { enabled: 'yes' })).toBe(false);
        expect(shouldAutoStartActivityRecorder('linux', { enabled: true })).toBe(true);
    });

    it('never starts in the headless server, even when enabled', () => {
        const headless = { ALMA_HEADLESS: '1' };
        expect(shouldAutoStartActivityRecorder('darwin', undefined, headless)).toBe(false);
        expect(shouldAutoStartActivityRecorder('darwin', { enabled: true }, headless)).toBe(false);
        expect(shouldAutoStartActivityRecorder('linux', { enabled: true }, headless)).toBe(false);
    });

    it('starts under the native desktop app, whose server is headless (alma-releases#434)', () => {
        const native = { ALMA_HEADLESS: '1', ALMA_NATIVE_BUNDLE: '1' };
        expect(shouldAutoStartActivityRecorder('darwin', undefined, native)).toBe(true);
        expect(shouldAutoStartActivityRecorder('darwin', { enabled: true }, native)).toBe(true);
        expect(shouldAutoStartActivityRecorder('darwin', { enabled: false }, native)).toBe(false);
        expect(shouldAutoStartActivityRecorder('linux', undefined, native)).toBe(false);
    });
});

describe('sensitive apps', () => {
    it('lists Bitwarden under its real bundle id and the Passwords app', () => {
        expect(DEFAULT_SENSITIVE_APPS).toContain('com.bitwarden.desktop');
        expect(DEFAULT_SENSITIVE_APPS).toContain('com.apple.Passwords');
        expect(DEFAULT_SENSITIVE_APPS).not.toContain('org.bitwarden.desktop');
    });

    it('upgrades an untouched old default to the current one', () => {
        expect(upgradeSensitiveApps(['com.apple.keychainaccess', 'com.1password.1password', 'org.bitwarden.desktop', 'com.lastpass.LastPass'])).toEqual(
            DEFAULT_SENSITIVE_APPS
        );
    });

    it("fixes Bitwarden's id in an edited list and keeps the rest", () => {
        expect(upgradeSensitiveApps(['org.bitwarden.desktop', 'com.example.vault'])).toEqual(['com.bitwarden.desktop', 'com.example.vault']);
        expect(upgradeSensitiveApps(['org.bitwarden.desktop', 'com.bitwarden.desktop'])).toEqual(['com.bitwarden.desktop']);
        const custom = ['com.example.vault'];
        expect(upgradeSensitiveApps(custom)).toBe(custom);
    });
});

describe('mergeActivityRecorderSettings', () => {
    it('persists an API config change into settings.activityRecorder, keeping the other settings', () => {
        const settings = { theme: 'dark', activityRecorder: { enabled: true, jpegQuality: 55 } };
        expect(mergeActivityRecorderSettings(settings, { jpegQuality: 80 })).toEqual({
            theme: 'dark',
            activityRecorder: { enabled: true, jpegQuality: 80 },
        });
    });

    it('creates the section when there is none', () => {
        expect(mergeActivityRecorderSettings({}, { enabled: false })).toEqual({ activityRecorder: { enabled: false } });
    });

    it('returns null when nothing changes', () => {
        expect(mergeActivityRecorderSettings({ activityRecorder: { enabled: true } }, { enabled: true })).toBeNull();
        expect(mergeActivityRecorderSettings({}, {})).toBeNull();
    });

    it('upgrades a stored sensitive-apps list', () => {
        const out = mergeActivityRecorderSettings({ activityRecorder: { sensitiveApps: ['org.bitwarden.desktop'] } }, {});
        expect(out).toEqual({ activityRecorder: { sensitiveApps: ['com.bitwarden.desktop'] } });
    });
});
