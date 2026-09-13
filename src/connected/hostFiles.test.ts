// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { downloadHostFile, normalizeHostFilePath, readHostFileAsDataUrl } from './hostFiles';
describe('connected host files', () => {
    afterEach(() => {
        vi.restoreAllMocks();
        vi.unstubAllGlobals();
        vi.useRealTimers();
    });
    it.each([
        ['file:///tmp/%E6%B5%8B%E8%AF%95.xlsx', '/tmp/测试.xlsx'],
        ['file:///C:/Work/Report.xlsx', 'C:/Work/Report.xlsx'],
        ['file://server/share/Report.xlsx', '//server/share/Report.xlsx'],
    ])('normalizes host file URI %s without assuming the office OS', (uri, path) => {
        expect(normalizeHostFilePath(uri)).toBe(path);
    });
    it('downloads encrypted host bytes, uses the basename and cleans up the object URL', async () => {
        vi.useFakeTimers();
        const blob = new Blob(['host bytes']);
        const fetch = vi.fn(async () => ({ ok: true, blob: async () => blob }));
        vi.stubGlobal('fetch', fetch);
        const NativeURL = URL;
        vi.stubGlobal(
            'URL',
            class extends NativeURL {
                static createObjectURL = vi.fn(() => 'blob:host-test');
                static revokeObjectURL = vi.fn();
            }
        );
        let name = '';
        vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
            name = this.download;
        });
        await downloadHostFile('file:///C:/Work/Report.xlsx', 'https://alma-e2e.local');
        expect(fetch).toHaveBeenCalledWith('https://alma-e2e.local/api/files-abs-binary?path=C%3A%2FWork%2FReport.xlsx');
        expect(name).toBe('Report.xlsx');
        expect(document.querySelector('a')).toBeNull();
        await vi.advanceTimersByTimeAsync(60_000);
        expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:host-test');
    });
    it('reads host file images over the tunnel instead of using a local-file IPC stub', async () => {
        vi.stubGlobal(
            'fetch',
            vi.fn(async () => ({ ok: true, blob: async () => new Blob(['image bytes'], { type: 'image/png' }) }))
        );
        expect(await readHostFileAsDataUrl('/tmp/image.png', 'https://alma-e2e.local')).toEqual({
            success: true,
            dataUrl: 'data:image/png;base64,aW1hZ2UgYnl0ZXM=',
        });
    });
    it('reports missing host files instead of presenting an empty successful preview', async () => {
        vi.stubGlobal(
            'fetch',
            vi.fn(async () => ({ ok: false, status: 404 }))
        );
        expect(await readHostFileAsDataUrl('/missing.png', 'https://alma-e2e.local')).toEqual({ success: false, error: 'Download failed (404)' });
    });
});
