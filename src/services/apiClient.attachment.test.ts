import { afterEach, describe, expect, it, vi } from 'vitest';
import { APIClient } from './apiClient';

afterEach(() => {
    vi.unstubAllGlobals();
});

describe('APIClient binary attachment upload', () => {
    it('streams PPTX bytes directly and returns a small native path', async () => {
        const fetchMock = vi.fn(
            async (_input: RequestInfo | URL, _init?: RequestInit) =>
                new Response(JSON.stringify({ filePath: 'C:\\Alma\\gallery_cache\\attachment-abc.pptx', filename: 'attachment-abc.pptx', size: 4 }), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json' },
                })
        );
        vi.stubGlobal('window', { apiServer: { getInfo: vi.fn(async () => ({ baseURL: 'http://127.0.0.1:23001' })) } });
        vi.stubGlobal('fetch', fetchMock);
        const file = new File(['pptx'], '季度 汇报.pptx', {
            type: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
        });

        const result = await new APIClient().uploadAttachmentFile(file);

        expect(result.filePath).toBe('C:\\Alma\\gallery_cache\\attachment-abc.pptx');
        expect(fetchMock).toHaveBeenCalledOnce();
        const [url, init] = fetchMock.mock.calls[0];
        expect(url).toBe('http://127.0.0.1:23001/api/attachments/file');
        expect(init?.body).toBe(file);
        expect(init?.headers).toMatchObject({
            'Content-Type': 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
            'X-Alma-Filename': encodeURIComponent('季度 汇报.pptx'),
        });
    });
});
