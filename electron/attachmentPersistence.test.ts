import { mkdtemp, readdir, readFile, rm } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { appendAttachmentChunk, ChunkedUploadError, finishChunkedAttachment, persistBinaryAttachment } from './attachmentPersistence';

const tempRoots: string[] = [];

afterEach(async () => {
    await Promise.all(tempRoots.splice(0).map(root => rm(root, { recursive: true, force: true })));
});

describe('binary attachment persistence', () => {
    it('writes exact PPTX bytes and ignores traversal in the supplied name', async () => {
        const root = await mkdtemp(path.join(os.tmpdir(), 'alma-attachment-'));
        tempRoots.push(root);
        const bytes = Buffer.from([0x50, 0x4b, 0x03, 0x04, 0, 1, 2, 3]);

        const result = await persistBinaryAttachment(root, bytes, encodeURIComponent('../../季度汇报.PPTX'));

        expect(path.dirname(result.filePath)).toBe(root);
        expect(result.filename).toMatch(/^attachment-[a-f0-9]{16}\.pptx$/);
        expect(await readFile(result.filePath)).toEqual(bytes);
        expect(result.size).toBe(bytes.length);
    });

    it('deduplicates concurrent uploads without corrupting the stored bytes', async () => {
        const root = await mkdtemp(path.join(os.tmpdir(), 'alma-attachment-'));
        tempRoots.push(root);
        const bytes = Buffer.alloc(64 * 1024, 0x5a);

        const results = await Promise.all([
            persistBinaryAttachment(root, bytes, encodeURIComponent('large.pptx')),
            persistBinaryAttachment(root, bytes, encodeURIComponent('large.pptx')),
        ]);

        expect(results[0].filePath).toBe(results[1].filePath);
        expect(await readFile(results[0].filePath)).toEqual(bytes);
    });
});

describe('chunked attachment upload', () => {
    it('joins the chunks into the file a single upload of the same bytes names', async () => {
        const root = await mkdtemp(path.join(os.tmpdir(), 'alma-attachment-'));
        tempRoots.push(root);
        const bytes = Buffer.from(Array.from({ length: 1000 }, (_, i) => i % 251));
        const id = 'upload-abcdef01';

        expect(await appendAttachmentChunk(root, id, 0, bytes.subarray(0, 400))).toEqual({ size: 400 });
        // A chunk sent again after a lost answer is refused with where the upload is.
        await expect(appendAttachmentChunk(root, id, 0 + 300, bytes.subarray(300, 700))).rejects.toMatchObject({ status: 409, size: 400 });
        expect(await appendAttachmentChunk(root, id, 400, bytes.subarray(400))).toEqual({ size: 1000 });
        await expect(finishChunkedAttachment(root, id, 1200, 'big.zip')).rejects.toBeInstanceOf(ChunkedUploadError);

        const done = await finishChunkedAttachment(root, id, 1000, encodeURIComponent('大文件.ZIP'));
        const single = await persistBinaryAttachment(root, bytes, encodeURIComponent('大文件.ZIP'));
        expect(done.filePath).toBe(single.filePath);
        expect(done.size).toBe(1000);
        expect(await readFile(done.filePath)).toEqual(bytes);
        expect(await readdir(path.join(root, '.uploads'))).toEqual([]);
    });

    it('starts over at offset 0 and refuses an id that could leave the folder', async () => {
        const root = await mkdtemp(path.join(os.tmpdir(), 'alma-attachment-'));
        tempRoots.push(root);
        await appendAttachmentChunk(root, 'again-12345678', 0, Buffer.from('stale bytes'));
        await appendAttachmentChunk(root, 'again-12345678', 0, Buffer.from('new'));
        const done = await finishChunkedAttachment(root, 'again-12345678', 3, 'a.txt');
        expect((await readFile(done.filePath)).toString()).toBe('new');
        await expect(appendAttachmentChunk(root, '../../etc/x', 0, Buffer.from('x'))).rejects.toMatchObject({ status: 400 });
    });
});
