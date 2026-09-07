import { mkdtemp, readFile, rm } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { persistBinaryAttachment } from './attachmentPersistence';

const tempRoots: string[] = [];

afterEach(async () => {
    await Promise.all(tempRoots.splice(0).map(root => rm(root, { recursive: true, force: true })));
});

describe('binary attachment persistence', () => {
    it('writes exact PPTX bytes and ignores traversal in the supplied name', async () => {
        const root = await mkdtemp(path.join(os.tmpdir(), 'alma-attachment-'));
        tempRoots.push(root);
        const bytes = Buffer.from([0x50, 0x4b, 0x03, 0x04, 0, 1, 2, 3]);

        const result = persistBinaryAttachment(root, bytes, encodeURIComponent('../../季度汇报.PPTX'));

        expect(path.dirname(result.filePath)).toBe(root);
        expect(result.filename).toMatch(/^attachment-[a-f0-9]{16}\.pptx$/);
        expect(await readFile(result.filePath)).toEqual(bytes);
        expect(result.size).toBe(bytes.length);
    });
});
