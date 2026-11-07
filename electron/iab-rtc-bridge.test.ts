import { describe, expect, it, vi } from 'vitest';

vi.mock('electron', () => ({ BrowserWindow: class {} }));

import { bridgeCanvasOptions } from './iab-rtc-bridge';

describe('bridgeCanvasOptions', () => {
    it('keeps the Linux bridge canvas off the GPU, where NVIDIA/Wayland feeds the encoder blank (green) frames', () => {
        expect(bridgeCanvasOptions('linux')).toEqual({ alpha: false, willReadFrequently: true });
    });

    it('keeps the low-latency accelerated canvas elsewhere', () => {
        expect(bridgeCanvasOptions('darwin')).toEqual({ alpha: false, desynchronized: true });
        expect(bridgeCanvasOptions('win32')).toEqual({ alpha: false, desynchronized: true });
    });
});
