import { describe, expect, it } from 'vitest';
import { linuxUsesTilingWm, shouldHideWindowControls } from './linuxWindowChrome';

describe('shouldHideWindowControls', () => {
    it('hides the cluster on tiling compositors', () => {
        expect(shouldHideWindowControls('linux', { HYPRLAND_INSTANCE_SIGNATURE: 'abc' })).toBe(true);
        expect(shouldHideWindowControls('linux', { XDG_CURRENT_DESKTOP: 'Hyprland' })).toBe(true);
        expect(shouldHideWindowControls('linux', { XDG_CURRENT_DESKTOP: 'sway' })).toBe(true);
        expect(shouldHideWindowControls('linux', { DESKTOP_SESSION: 'i3' })).toBe(true);
        expect(shouldHideWindowControls('linux', { NIRI_SOCKET: '/run/niri.sock' })).toBe(true);
    });

    it('keeps it on stacking desktops and other platforms', () => {
        expect(shouldHideWindowControls('linux', { XDG_CURRENT_DESKTOP: 'ubuntu:GNOME' })).toBe(false);
        expect(shouldHideWindowControls('linux', { XDG_CURRENT_DESKTOP: 'KDE' })).toBe(false);
        expect(shouldHideWindowControls('linux', {})).toBe(false);
        expect(shouldHideWindowControls('win32', { XDG_CURRENT_DESKTOP: 'Hyprland' })).toBe(false);
        expect(linuxUsesTilingWm({ XDG_CURRENT_DESKTOP: 'X-Cinnamon' })).toBe(false);
    });

    it('honours ALMA_WINDOW_CONTROLS', () => {
        expect(shouldHideWindowControls('linux', { HYPRLAND_INSTANCE_SIGNATURE: 'abc', ALMA_WINDOW_CONTROLS: 'show' })).toBe(false);
        expect(shouldHideWindowControls('linux', { XDG_CURRENT_DESKTOP: 'GNOME', ALMA_WINDOW_CONTROLS: 'hide' })).toBe(true);
        expect(shouldHideWindowControls('darwin', { ALMA_WINDOW_CONTROLS: 'hide' })).toBe(false);
    });
});
