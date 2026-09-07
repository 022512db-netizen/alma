import { afterEach, describe, expect, it, vi } from 'vitest';
import { getLocalFilePath } from './localFilePath';

describe('getLocalFilePath', () => {
    afterEach(() => vi.unstubAllGlobals());

    it('uses the Electron webUtils bridge when File.path is unavailable', () => {
        const file = new File(['binary'], 'deck.pptx', {
            type: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
        });
        const getPathForFile = vi.fn(() => '/tmp/deck.pptx');
        vi.stubGlobal('window', { getPathForFile });

        expect(getLocalFilePath(file)).toBe('/tmp/deck.pptx');
        expect(getPathForFile).toHaveBeenCalledWith(file);
    });

    it('keeps the legacy path fallback for older Electron builds', () => {
        const file = Object.assign(new File([], 'deck.pptx'), { path: '/legacy/deck.pptx' });
        const getPathForFile = vi.fn(() => '/new/deck.pptx');
        vi.stubGlobal('window', { getPathForFile });

        expect(getLocalFilePath(file)).toBe('/legacy/deck.pptx');
        expect(getPathForFile).not.toHaveBeenCalled();
    });
});
