import { describe, expect, it, vi } from 'vitest';

vi.mock('electron', () => ({ desktopCapturer: {}, screen: {} }));

const { xdotoolKey } = await import('./screen-linux');

describe('xdotoolKey', () => {
    it('speaks the helper combos as X keysyms', () => {
        expect(xdotoolKey('Enter')).toBe('Return');
        expect(xdotoolKey('delete')).toBe('BackSpace');
        expect(xdotoolKey('cmd+shift+left')).toBe('ctrl+shift+Left');
        expect(xdotoolKey('opt+f4')).toBe('alt+F4');
        expect(xdotoolKey('ctrl+/')).toBe('ctrl+slash');
    });

    it('turns Mac shortcuts into what they do on Linux', () => {
        expect(xdotoolKey('cmd+v')).toBe('ctrl+v');
        expect(xdotoolKey('cmd+tab')).toBe('alt+Tab');
        expect(xdotoolKey('cmd+space')).toBe('super+space');
    });

    it('refuses what it cannot name', () => {
        expect(xdotoolKey('hyper+x')).toBeNull();
        expect(xdotoolKey('cmd+é')).toBeNull();
    });
});
