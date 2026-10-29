import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { appendUploadPart, uploadName } from './index';

describe('uploadName', () => {
    it('keeps a plain name', () => {
        expect(uploadName('report 2026.pdf')).toBe('report 2026.pdf');
        expect(uploadName('笔记.md')).toBe('笔记.md');
    });

    it('drops folders and leading dots', () => {
        expect(uploadName('../../etc/passwd')).toBe('passwd');
        expect(uploadName('a\\b\\c.txt')).toBe('c.txt');
        expect(uploadName('.env')).toBe('env');
        expect(uploadName('..')).toBeUndefined();
    });

    it('refuses what is not a name', () => {
        expect(uploadName(undefined)).toBeUndefined();
        expect(uploadName(['a.txt'])).toBeUndefined();
        expect(uploadName('   ')).toBeUndefined();
    });
});

describe('appendUploadPart', () => {
    const dataDir = () => fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-upload-'));

    it('puts the parts together in order', () => {
        const dir = dataDir();
        const id = 'b1f0c2d4-0000-4000-8000-000000000001';
        expect(appendUploadPart(dir, id, 0, Buffer.from('abc'))).toMatchObject({ size: 3 });
        const last = appendUploadPart(dir, id, 3, Buffer.from('de'));
        expect(last).toMatchObject({ size: 5 });
        expect(fs.readFileSync((last as { file: string }).file, 'utf8')).toBe('abcde');
    });

    it('refuses a part out of order and an id it did not start', () => {
        const dir = dataDir();
        const id = 'b1f0c2d4-0000-4000-8000-000000000002';
        appendUploadPart(dir, id, 0, Buffer.from('abc'));
        expect(appendUploadPart(dir, id, 2, Buffer.from('x'))).toMatchObject({ status: 409 });
        expect(appendUploadPart(dir, 'b1f0c2d4-unknown', 3, Buffer.from('x'))).toMatchObject({ status: 409 });
    });

    it('refuses an id that could leave the folder', () => {
        expect(appendUploadPart(dataDir(), '../../evil', 0, Buffer.from('x'))).toMatchObject({ status: 400 });
        expect(appendUploadPart(dataDir(), 'abcdefgh', -1, Buffer.from('x'))).toMatchObject({ status: 400 });
    });
});
