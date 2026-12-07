import { describe, expect, it, vi } from 'vitest';

// The app names each monitor by its adapter (Discord: SongRenShuo: four
// remote-desktop tools' virtual displays read "Display 1…4").
const displays = [
    { id: 11, label: 'NVIDIA GeForce GTX 1650', bounds: { x: 0, y: 0, width: 1024, height: 768 }, scaleFactor: 1 },
    { id: 12, label: 'ToDesk Virtual Display', bounds: { x: 1024, y: 0, width: 1920, height: 1080 }, scaleFactor: 1 },
    { id: 13, label: 'ToDesk Virtual Display', bounds: { x: 2944, y: 0, width: 1920, height: 1080 }, scaleFactor: 1 },
    { id: 14, label: '\\\\.\\DISPLAY4', bounds: { x: 4864, y: 0, width: 800, height: 600 }, scaleFactor: 1 },
];
vi.mock('./headless/electron-shim', () => ({
    app: {},
    desktopCapturer: {},
    nativeImage: {},
    screen: { getAllDisplays: () => displays, getPrimaryDisplay: () => displays[1] },
}));

const { windowsDisplays } = await import('./screen-windows');

describe('windowsDisplays', () => {
    it("names each by the app's label, numbers twins, and leaves bare device names out", async () => {
        const list = await windowsDisplays();
        expect(list.map(d => d.name)).toEqual(['NVIDIA GeForce GTX 1650', 'ToDesk Virtual Display 2', 'ToDesk Virtual Display 3', 'Display 4']);
        expect(list.find(d => d.primary)?.id).toBe(12);
    });
});
