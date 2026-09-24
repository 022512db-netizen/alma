import { describe, expect, it } from 'vitest';

import { isWaylandSession, screenCaptureWouldPrompt, shouldAutoStartActivityRecorder } from './activityRecorderPolicy';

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
});
