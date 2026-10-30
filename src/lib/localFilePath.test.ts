import { afterEach, describe, expect, it, vi } from 'vitest';
import { getLocalFilePath, isAbsolutePath } from './localFilePath';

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

    const withPath = (p: string) => {
        vi.stubGlobal('window', { getPathForFile: () => p });
        return getLocalFilePath(new File(['x'], 'a.txt'));
    };

    it('returns Windows drive and UNC paths', () => {
        expect(withPath('C:\\Users\\me\\a.txt')).toBe('C:\\Users\\me\\a.txt');
        expect(withPath('\\\\nas\\share\\a.txt')).toBe('\\\\nas\\share\\a.txt');
        expect(isAbsolutePath('D:/work/a.txt')).toBe(true);
    });

    it('drops the relative name an archive window reports, so the bytes get read instead', () => {
        expect(withPath('docs\\a.txt')).toBeUndefined();
        expect(withPath('a.txt')).toBeUndefined();
        expect(isAbsolutePath('D:a.txt')).toBe(false);
    });
});
