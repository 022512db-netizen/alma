import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { appendUploadPart, pruneUploads, UPLOAD_KEEP_MS, uploadName } from './index';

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

describe('pruneUploads', () => {
    it('takes away what the phone sent two weeks ago, keeps the rest', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-upload-'));
        const up = path.join(dir, 'uploads');
        const now = Date.now();
        const old = new Date(now - UPLOAD_KEEP_MS - 60_000);
        fs.mkdirSync(path.join(up, '20261101-000000-aaaaaaaa'), { recursive: true });
        fs.writeFileSync(path.join(up, '20261101-000000-aaaaaaaa', 'a.pdf'), 'x');
        fs.utimesSync(path.join(up, '20261101-000000-aaaaaaaa'), old, old);
        fs.writeFileSync(path.join(up, '20261101-000000-bbbbbbbb.png'), 'x');
        fs.utimesSync(path.join(up, '20261101-000000-bbbbbbbb.png'), old, old);
        fs.writeFileSync(path.join(up, '20261205-000000-cccccccc.png'), 'x');
        fs.mkdirSync(path.join(up, '.partial'));
        fs.utimesSync(path.join(up, '.partial'), old, old);
        expect(pruneUploads(dir, now, true)).toBe(2);
        expect(fs.readdirSync(up).sort()).toEqual(['.partial', '20261205-000000-cccccccc.png']);
        // Once an hour.
        fs.writeFileSync(path.join(up, 'd.png'), 'x');
        fs.utimesSync(path.join(up, 'd.png'), old, old);
        expect(pruneUploads(dir, now + 60_000)).toBe(0);
        expect(pruneUploads(dir, now + 3_700_000)).toBe(1);
        expect(pruneUploads(path.join(dir, 'none'), now, true)).toBe(0);
    });
});
