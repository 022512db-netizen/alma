import { describe, expect, it, vi } from 'vitest';

vi.mock('electron', () => ({ desktopCapturer: {}, screen: {} }));

const { jpegSize, wtypeKey, xdotoolKey } = await import('./screen-linux');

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

describe('wtypeKey', () => {
    it('holds the modifiers around the key', () => {
        expect(wtypeKey('return')).toEqual(['-k', 'Return']);
        expect(wtypeKey('cmd+shift+left')).toEqual(['-M', 'ctrl', '-M', 'shift', '-k', 'Left', '-m', 'ctrl', '-m', 'shift']);
        expect(wtypeKey('cmd+space')).toEqual(['-M', 'logo', '-k', 'space', '-m', 'logo']);
    });
});

describe('jpegSize', () => {
    it('reads the frame header past other segments', () => {
        const app0 = [0xff, 0xe0, 0x00, 0x04, 0x00, 0x00];
        const sof = [0xff, 0xc0, 0x00, 0x11, 0x08, 0x02, 0xd0, 0x05, 0x00, 0x03];
        expect(jpegSize(Buffer.from([0xff, 0xd8, ...app0, ...sof, 0, 0, 0]))).toEqual({ width: 1280, height: 720 });
        expect(jpegSize(Buffer.from([0xff, 0xd8, 0x00]))).toBeNull();
    });
});
